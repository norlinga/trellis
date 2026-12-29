package evidence

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/norlinga/trellis/internal/graph"
	"github.com/norlinga/trellis/internal/lint"
	"github.com/norlinga/trellis/internal/parser"
)

type Coverage struct {
	Contracts      int    `json:"contracts" jsonschema:"contracts searched for providers and consumers"`
	Skipped        []File `json:"skipped" jsonschema:"contracts and folders that could not be searched, and links that leave the root, so their dependencies are unknown. Hidden folders are never searched and are not listed"`
	SkippedOmitted int    `json:"skipped_omitted"`
}

type testLink struct {
	value  string
	quoted bool
}

// unit is one readable contract with the metadata that answers need.
type unit struct {
	sidecar          *graph.Sidecar
	raw              []byte
	tests            []testLink
	owner, stability string
}

// snapshot is one reading of the workspace. Every answer comes from a single
// snapshot, so its parts describe the same files.
type snapshot struct {
	units   map[string]*unit
	graph   *graph.Graph
	skipped []File
	// The first entries of skipped, before links that are not followed.
	failures int
	policies []string
}

// ordered lists the contracts by path, so that answers are repeatable.
func (s *snapshot) ordered() []*unit {
	units := make([]*unit, 0, len(s.units))
	for _, path := range slices.Sorted(maps.Keys(s.units)) {
		units = append(units, s.units[path])
	}
	return units
}

// providers names each contract once, even if it repeats the handle.
func (s *snapshot) providers(h graph.Handle) []string {
	var paths []string
	for _, p := range s.graph.ProvidersOf(h) {
		if !slices.Contains(paths, p.Path) {
			paths = append(paths, p.Path)
		}
	}
	return paths
}

// coverage reports what the graph covers. The contract at the
// relative path except is left out, because an answer about it already states its condition.
func (s *snapshot) coverage(except string) Coverage {
	c := Coverage{Contracts: len(s.units), Skipped: []File{}}
	for _, file := range s.skipped {
		if file.Path == except {
			continue
		}
		if len(c.Skipped) < maxSkipped {
			c.Skipped = append(c.Skipped, file)
		} else {
			c.SkippedOmitted++
		}
	}
	return c
}

// snapshot reads every contract under the root. Unlike CLI discovery it continues past
// folders it cannot read, and reports whatever it left out.
func (w *Workspace) snapshot() (*snapshot, error) {
	shot := &snapshot{units: map[string]*unit{}}
	var sidecars []*graph.Sidecar
	var skipped, linked []File
	err := filepath.WalkDir(w.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == w.root {
				return errors.New("cannot read the workspace root")
			}
			if !os.IsNotExist(err) {
				skipped = append(skipped, File{Path: w.rel(path), State: unreadable, Detail: "cannot read the folder"})
			}
			return nil
		}
		if entry.IsDir() {
			if path != w.root && strings.HasPrefix(entry.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, lint.PolicyExtension) {
			// Example packs are reference material, as for the CLI.
			if !slices.Contains(strings.Split(filepath.Dir(w.rel(path)), "/"), "examples") {
				shot.policies = append(shot.policies, path)
			}
			return nil
		}
		if !strings.HasSuffix(path, ".trellis") {
			if entry.Type()&fs.ModeSymlink != 0 && !strings.HasPrefix(entry.Name(), ".") {
				file := File{Path: w.rel(path), State: unreadable}
				real, err := w.locate(path)
				if !isWithin(w.root, real) {
					file.Detail = "symbolic link outside the workspace, not followed"
				} else if err != nil {
					file.Detail = "symbolic link that cannot be resolved"
				} else if info, err := os.Lstat(real); err == nil && info.IsDir() {
					file.Detail = "symbolic link to a folder, not followed"
				} else {
					return nil
				}
				linked = append(linked, file)
			}
			return nil
		}
		raw, file := w.readContract(path)
		switch file.State {
		case missing: // removed during the walk
			return nil
		case present:
			u, err := parse(path, raw)
			if err == nil {
				shot.units[path] = u
				sidecars = append(sidecars, u.sidecar)
				return nil
			}
			file.State, file.Detail = invalid, err.Error()
		}
		skipped = append(skipped, file)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Package managers can create many links. List real failures first.
	shot.failures = len(skipped)
	shot.skipped = append(skipped, linked...)
	shot.graph = graph.Build(sidecars)
	return shot, nil
}

func parse(path string, raw []byte) (*unit, error) {
	tree, err := parser.Parse(raw)
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	if tree.RootNode().HasError() {
		return nil, errors.New("invalid Trellis syntax")
	}
	u := &unit{raw: raw}
	for _, entry := range parser.Frontmatter(tree, raw) {
		value := strings.Trim(entry.Value, "\"")
		switch entry.Key {
		case "@test":
			u.tests = append(u.tests, testLink{value: value, quoted: entry.ValueKind == "quoted_string"})
		case "@owner":
			u.owner = value
		case "@stability":
			u.stability = value
		}
	}
	u.sidecar, err = graph.Extract(tree, raw, path)
	return u, err
}
