// Package coverage discovers source and contract pairs using project globs.
package coverage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

const File = ".trellis-coverage"

type Scope struct {
	Include, Exclude []string
	Ignore           []string // left out of coverage and of checks on the whole project
}

// Load reads the project scope from a file system that may hold none.
func Load(files fs.FS) (Scope, error) {
	var s Scope
	err := s.load(files, File)
	return s, err
}

// Ignores reports whether the project leaves a source and its contract out.
func (s Scope) Ignores(source string) bool { return matchesCoverage(s.Ignore, source) }

// Includes applies the include and exclude lines only.
func (s Scope) Includes(source string) bool {
	return (len(s.Include) == 0 || matchesCoverage(s.Include, source)) && !matchesCoverage(s.Exclude, source)
}

func (s *Scope) load(files fs.FS, name string) error {
	data, err := fs.ReadFile(files, File)
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = &fs.PathError{Op: strings.TrimSuffix(pe.Op, "at"), Path: name, Err: pe.Err}
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, pattern, _ := strings.Cut(line, " ")
		pattern = strings.TrimSpace(pattern)
		switch key {
		case "include":
			s.Include = append(s.Include, pattern)
		case "exclude":
			s.Exclude = append(s.Exclude, pattern)
		case "ignore":
			s.Ignore = append(s.Ignore, pattern)
		default:
			return fmt.Errorf("%s:%d: expected include, exclude or ignore followed by a glob", name, i+1)
		}
	}
	for _, patterns := range [][]string{s.Include, s.Exclude, s.Ignore} {
		for _, pattern := range patterns {
			if !fs.ValidPath(pattern) || pattern == "." || !doublestar.ValidatePattern(pattern) {
				return fmt.Errorf("invalid root-relative coverage glob %q", pattern)
			}
		}
	}
	return nil
}

func matchesCoverage(patterns []string, name string) bool {
	for _, pattern := range patterns {
		if doublestar.MatchUnvalidated(pattern, name) {
			return true
		}
	}
	return false
}

type Pair struct{ Source, Sidecar bool }

// Match both halves on the source name so that deletion of a source file
// cannot hide its remaining sidecar. Only regular files count as either half.
func (s Scope) Discover(root string) (map[string]Pair, error) {
	return s.discover(os.DirFS(root), root)
}

// DiscoverIn reads another file system, such as one that cannot leave a root.
func (s Scope) DiscoverIn(files fs.FS) (map[string]Pair, error) { return s.discover(files, ".") }

func (s Scope) discover(files fs.FS, root string) (map[string]Pair, error) {
	if err := s.load(files, filepath.Join(root, File)); err != nil {
		return nil, err
	}
	pairs := make(map[string]Pair)
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name != "." && strings.HasPrefix(entry.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if name == "." {
			return fmt.Errorf("%s is not a directory", root)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		source, sidecar := strings.CutSuffix(name, ".trellis")
		if source == File || strings.HasSuffix(source, ".trellis-policy") ||
			!s.Includes(source) || s.Ignores(source) {
			return nil
		}
		pair := pairs[source]
		if sidecar {
			pair.Sidecar = true
		} else {
			pair.Source = true
		}
		pairs[source] = pair
		return nil
	})
	return pairs, err
}
