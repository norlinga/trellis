package evidence

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/norlinga/trellis/internal/graph"
	"github.com/norlinga/trellis/internal/parser"
)

// Limits keep one answer readable. Omitted counts report what was left out.
const (
	maxConsumers = 100
	maxSkipped   = 20
	maxContract  = 1 << 20
)

// States of a file. Missing means nothing exists at the path. Unavailable
// means something does, but Trellis could not or would not read it.
const (
	present    = "present"
	missing    = "missing"
	invalid    = "invalid"
	unreadable = "unavailable"
	outside    = "outside"
)

// Workspace answers questions about the saved files under one directory.
type Workspace struct{ given, root string }

type File struct {
	Path   string `json:"path" jsonschema:"path relative to the workspace root"`
	State  string `json:"state" jsonschema:"present, missing, invalid (contract syntax) or unavailable"`
	Detail string `json:"detail,omitempty"`
}

type Contract struct {
	File
	Text string `json:"text,omitempty" jsonschema:"the complete saved sidecar, quoted repository content"`
}

type Provided struct {
	Handle      string `json:"handle"`
	Source      string `json:"source,omitempty" jsonschema:"source anchor as written"`
	Description string `json:"description,omitempty"`
}

type Consumed struct {
	Handle      string   `json:"handle"`
	Description string   `json:"description,omitempty"`
	State       string   `json:"state" jsonschema:"resolved, unresolved or ambiguous (several providers)"`
	Providers   []string `json:"providers" jsonschema:"contracts that provide this handle"`
}

type Consumer struct {
	Handle   string `json:"handle"`
	Contract string `json:"contract"`
}

type Test struct {
	Link   string `json:"link" jsonschema:"the @test value as written"`
	Path   string `json:"path,omitempty" jsonschema:"path relative to the workspace root"`
	State  string `json:"state" jsonschema:"present, missing, unavailable, invalid (not a relative path) or outside (beyond the root, not read)"`
	Detail string `json:"detail,omitempty"`
}

type SavedState struct {
	Status          string `json:"status" jsonschema:"current, untracked (no baseline), missing (no contract), unavailable (inspection failed) or the inputs that changed"`
	ID              string `json:"review_id,omitempty" jsonschema:"identifies the exact saved files inspected, grants no authorization"`
	ContractChanged bool   `json:"contract_changed"`
	Detail          string `json:"detail,omitempty"`
}

type Coverage struct {
	Contracts      int    `json:"contracts" jsonschema:"contracts searched for providers and consumers"`
	Skipped        []File `json:"skipped" jsonschema:"contracts and folders that could not be searched, so their dependencies are unknown. Hidden folders are never searched and are not listed"`
	SkippedOmitted int    `json:"skipped_omitted"`
}

type Context struct {
	Source           File       `json:"source"`
	Contract         Contract   `json:"contract"`
	Review           SavedState `json:"review"`
	Provides         []Provided `json:"provides"`
	Consumes         []Consumed `json:"consumes"`
	Consumers        []Consumer `json:"consumers" jsonschema:"declared direct consumers of the provided handles"`
	ConsumersOmitted int        `json:"consumers_omitted"`
	Tests            []Test     `json:"tests" jsonschema:"every test link in source order, says nothing about whether tests passed"`
	Graph            Coverage   `json:"graph"`
}

// Open fixes the root for the life of a server, with symlinks resolved.
func Open(root string) (*Workspace, error) {
	given, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(given)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}
	return &Workspace{given: given, root: resolved}, nil
}

func (w *Workspace) rel(path string) string {
	rel, err := filepath.Rel(w.root, path)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

func isWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

// resolveParents follows symlinks in every existing parent of path but not
// in the final name. Parents that do not exist keep their spelling.
func resolveParents(path string) (string, error) {
	tail := filepath.Base(path)
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		resolved, err := filepath.EvalSymlinks(dir)
		if err == nil {
			return filepath.Join(resolved, tail), nil
		}
		if !os.IsNotExist(err) || dir == filepath.Dir(dir) {
			return "", err
		}
		// A dangling link has an unknown target, so refuse to look past it.
		if _, err := os.Lstat(dir); err == nil {
			return "", fmt.Errorf("%s: broken symbolic link", filepath.Base(dir))
		}
		tail = filepath.Join(filepath.Base(dir), tail)
	}
}

// sidecarPath accepts a source or sidecar name and returns its real location.
func (w *Workspace) sidecarPath(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errors.New("supply a source or contract path")
	}
	if filepath.IsAbs(name) {
		if rel, err := filepath.Rel(w.given, name); err == nil && filepath.IsLocal(rel) {
			name = rel
		} else if rel, err := filepath.Rel(w.root, name); err == nil && filepath.IsLocal(rel) {
			name = rel
		}
	}
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("%s is outside the workspace root", name)
	}
	path := filepath.Join(w.root, name)
	resolved, err := resolveParents(strings.TrimSuffix(path, ".trellis") + ".trellis")
	if err != nil {
		return "", fmt.Errorf("%s cannot be resolved inside the workspace root", name)
	}
	if !isWithin(w.root, resolved) {
		return "", fmt.Errorf("%s is outside the workspace root", name)
	}
	if !InScope(w.root, resolved) {
		return "", fmt.Errorf("%s is in a hidden directory, which Trellis does not inspect", name)
	}
	if info, err := os.Lstat(graph.SourcePathFor(resolved)); err == nil && info.IsDir() {
		return "", fmt.Errorf("%s is a directory, name one source or contract", name)
	}
	return resolved, nil
}

// fileState never follows a final symlink. Fingerprints refuse them too.
func fileState(path string) (state, detail string) {
	info, err := os.Lstat(path)
	switch {
	case os.IsNotExist(err):
		return missing, ""
	case err != nil:
		return unreadable, err.Error()
	case !info.Mode().IsRegular():
		return unreadable, "expected a regular file"
	}
	f, err := os.Open(path)
	if err != nil {
		return unreadable, "cannot open the file"
	}
	f.Close()
	return present, ""
}

// readContract reads through an os.Root, so a symlink swapped in after the
// checks above still cannot redirect the read outside the workspace.
func (w *Workspace) readContract(path string) ([]byte, File) {
	file := File{Path: w.rel(path)}
	if file.State, file.Detail = fileState(path); file.State != present {
		return nil, file
	}
	fail := func(detail string) ([]byte, File) {
		file.State, file.Detail = unreadable, detail
		return nil, file
	}
	if info, err := os.Lstat(path); err != nil || info.Size() > maxContract {
		return fail("larger than 1 MiB")
	}
	root, err := os.OpenRoot(w.root)
	if err != nil {
		return fail("cannot open the workspace root")
	}
	defer root.Close()
	raw, err := root.ReadFile(filepath.FromSlash(file.Path))
	if err != nil {
		return fail("cannot read the file")
	}
	return raw, file
}

func (w *Workspace) test(sidecar, link string) Test {
	t := Test{Link: link, State: outside}
	if link == "" || filepath.IsAbs(link) || filepath.VolumeName(link) != "" {
		t.State, t.Detail = invalid, "expected a relative path"
		return t
	}
	path := filepath.Join(filepath.Dir(sidecar), link)
	if !isWithin(w.root, path) {
		return t
	}
	t.Path = w.rel(path)
	resolved, err := resolveParents(path)
	if err != nil {
		t.State, t.Detail = unreadable, "cannot resolve the linked path"
		return t
	}
	if !isWithin(w.root, resolved) {
		return t
	}
	// Fingerprints accept a linked test that is itself a local symlink.
	if real, err := filepath.EvalSymlinks(resolved); err == nil {
		if !isWithin(w.root, real) {
			return t
		}
		resolved = real
	}
	t.State, t.Detail = fileState(resolved)
	return t
}

// peers loads every other contract. Unlike CLI discovery it continues past
// folders it cannot read, and reports whatever it left out.
func (w *Workspace) peers(target string) ([]*graph.Sidecar, []File, error) {
	var peers []*graph.Sidecar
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
		if !strings.HasSuffix(path, ".trellis") {
			if entry.Type()&fs.ModeSymlink != 0 && !strings.HasPrefix(entry.Name(), ".") {
				if info, err := os.Stat(path); err == nil && info.IsDir() {
					linked = append(linked, File{Path: w.rel(path), State: unreadable, Detail: "symbolic link to a folder, not followed"})
				}
			}
			return nil
		}
		if path == target {
			return nil
		}
		raw, file := w.readContract(path)
		switch file.State {
		case missing: // removed during the walk
			return nil
		case present:
			sidecar, _, err := parse(path, raw)
			if err == nil {
				peers = append(peers, sidecar)
				return nil
			}
			file.State, file.Detail = invalid, err.Error()
		}
		skipped = append(skipped, file)
		return nil
	})
	// Package managers can create many links. List real failures first.
	return peers, append(skipped, linked...), err
}

func parse(path string, raw []byte) (*graph.Sidecar, []string, error) {
	tree, err := parser.Parse(raw)
	if err != nil {
		return nil, nil, err
	}
	defer tree.Close()
	if tree.RootNode().HasError() {
		return nil, nil, errors.New("invalid Trellis syntax")
	}
	var links []string
	for _, entry := range parser.Frontmatter(tree, raw) {
		if entry.Key == "@test" {
			links = append(links, strings.Trim(entry.Value, "\""))
		}
	}
	sidecar, err := graph.Extract(tree, raw, path)
	return sidecar, links, err
}

// Context gathers what a change to one unit must preserve. It rereads the
// saved files on each call, so it sees edits made by other tools.
func (w *Workspace) Context(name string) (*Context, error) {
	path, err := w.sidecarPath(name)
	if err != nil {
		return nil, err
	}
	source := graph.SourcePathFor(path)
	c := &Context{
		Provides: []Provided{}, Consumes: []Consumed{}, Consumers: []Consumer{}, Tests: []Test{},
		Graph: Coverage{Skipped: []File{}},
	}
	c.Source.Path = w.rel(source)
	c.Source.State, c.Source.Detail = fileState(source)

	raw, file := w.readContract(path)
	c.Contract.File = file
	var target *graph.Sidecar
	switch {
	case file.State != present:
	case !utf8.Valid(raw):
		c.Contract.State, c.Contract.Detail = unreadable, "not valid UTF-8, so the text cannot be returned exactly"
	default:
		c.Contract.Text = string(raw)
		var links []string
		if target, links, err = parse(path, raw); err != nil {
			c.Contract.State, c.Contract.Detail = invalid, err.Error()
		}
		for _, link := range links {
			c.Tests = append(c.Tests, w.test(path, link))
		}
	}

	peers, skipped, err := w.peers(path)
	if err != nil {
		return nil, err
	}
	if target != nil {
		peers = append(peers, target)
	}
	c.Graph.Contracts = len(peers)
	c.Graph.SkippedOmitted = max(0, len(skipped)-maxSkipped)
	c.Graph.Skipped = append(c.Graph.Skipped, skipped[:min(len(skipped), maxSkipped)]...)
	if target != nil {
		w.dependencies(c, graph.Build(peers), target)
	}

	review := SavedReview(w.root, path)
	if review == nil {
		switch c.Contract.State {
		case missing:
			c.Review.Status = missing
		case unreadable: // a symlink that is broken or leaves the root
			c.Review = SavedState{Status: unreadable, Detail: c.Contract.Detail}
		default:
			return nil, errors.New("files changed during inspection, retry")
		}
		return c, nil
	}
	// The text, handles and review ID must describe the same saved bytes.
	if c.Contract.State == missing || (review.Raw != nil && raw != nil && !bytes.Equal(review.Raw, raw)) {
		return nil, errors.New("files changed during inspection, retry")
	}
	c.Review = SavedState{Status: review.Status, ID: review.ID, ContractChanged: review.ContractChanged, Detail: c.problem(review)}
	return c, nil
}

// problem explains an unavailable review from evidence already in the answer.
// Raw file errors can name paths outside the root.
func (c *Context) problem(review *Review) string {
	if review.Status != unreadable {
		return review.Detail
	}
	if c.Contract.State != present {
		return "the contract is " + c.Contract.State
	}
	if c.Source.State != present {
		return "the source is " + c.Source.State
	}
	for _, test := range c.Tests {
		if test.State != present {
			return fmt.Sprintf("linked test %q is %s", test.Link, test.State)
		}
	}
	return review.Detail
}

func (w *Workspace) dependencies(c *Context, g *graph.Graph, target *graph.Sidecar) {
	for _, p := range target.Provides {
		item := Provided{Handle: p.Handle.String(), Description: p.Description}
		if p.SourceAnchor != nil {
			item.Source = p.SourceAnchor.Value
		}
		c.Provides = append(c.Provides, item)
	}
	for _, d := range target.Consumes {
		item := Consumed{Handle: d.Handle.String(), Description: d.Description, State: "resolved", Providers: []string{}}
		for _, p := range g.ProvidersOf(d.Handle) {
			if path := w.rel(p.Path); !slices.Contains(item.Providers, path) {
				item.Providers = append(item.Providers, path)
			}
		}
		switch len(item.Providers) {
		case 0:
			item.State = "unresolved"
		case 1:
		default:
			item.State = "ambiguous"
		}
		c.Consumes = append(c.Consumes, item)
	}
	// A handle repeated in one contract is still one dependency.
	seen := map[Consumer]bool{}
	for _, e := range g.Dependents(target) {
		consumer := Consumer{Handle: e.Handle.String(), Contract: w.rel(e.From.Path)}
		if seen[consumer] {
			continue
		}
		seen[consumer] = true
		if len(c.Consumers) < maxConsumers {
			c.Consumers = append(c.Consumers, consumer)
		} else {
			c.ConsumersOmitted++
		}
	}
}
