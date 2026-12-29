package evidence

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/norlinga/trellis/internal/graph"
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
	Contract string   `json:"contract"`
	Handles  []string `json:"handles" jsonschema:"provided handles this contract declares that it consumes"`
}

type Test struct {
	Link   string `json:"link" jsonschema:"the @test value as written"`
	Path   string `json:"path,omitempty" jsonschema:"path relative to the workspace root"`
	State  string `json:"state" jsonschema:"present, missing, unavailable, invalid (not a quoted relative path) or outside (beyond the root, not read)"`
	Detail string `json:"detail,omitempty"`
}

type SavedState struct {
	Status          string `json:"status" jsonschema:"current, untracked (no baseline), missing (no contract), unavailable (inspection failed) or the inputs that changed"`
	ID              string `json:"review_id,omitempty" jsonschema:"identifies the exact saved files inspected, grants no authorization"`
	ContractChanged bool   `json:"contract_changed"`
	Detail          string `json:"detail,omitempty"`
}

type Context struct {
	Source           File       `json:"source"`
	Contract         Contract   `json:"contract"`
	Review           SavedState `json:"review"`
	Provides         []Provided `json:"provides"`
	Consumes         []Consumed `json:"consumes"`
	Consumers        []Consumer `json:"consumers" jsonschema:"contracts that declare a direct dependency on this unit, undeclared and indirect dependents are absent"`
	ConsumersOmitted int        `json:"consumers_omitted" jsonschema:"consuming contracts beyond the limit"`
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

// errNotFolder means that a file stands where the path needs a folder, so
// nothing can exist at the path.
var errNotFolder = errors.New("expected a folder")

// locate finds where a path under the root really points, following every
// symlink, including broken ones. It stops where a link leaves the root, even
// if the link later returns, because looking further would reveal what exists
// outside. Check the location against the root before looking at err.
func (w *Workspace) locate(path string) (string, error) {
	separator := string(filepath.Separator)
	resolved := filepath.VolumeName(path) + separator
	pending := strings.Split(strings.TrimPrefix(path, filepath.VolumeName(path)), separator)
	for links := 0; len(pending) > 0; {
		name := pending[0]
		pending = pending[1:]
		if name == "" || name == "." {
			continue
		}
		next := filepath.Join(resolved, name)
		if !isWithin(w.root, next) && !isWithin(next, w.root) {
			return next, nil
		}
		info, err := os.Lstat(next)
		if os.IsNotExist(err) && !slices.Contains(pending, "..") {
			return filepath.Join(append([]string{next}, pending...)...), nil
		}
		if err != nil {
			return next, err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			if !info.IsDir() && len(pending) > 0 {
				return next, errNotFolder
			}
			resolved = next
			continue
		}
		target, err := os.Readlink(next)
		if links++; err == nil && links > 100 {
			err = errors.New("too many symbolic links")
		}
		if err != nil {
			return next, err
		}
		if filepath.IsAbs(target) {
			// Links may spell the root the way the operator did.
			if rest, ok := strings.CutPrefix(target, w.given); ok && (rest == "" || os.IsPathSeparator(rest[0])) {
				target = w.root + rest
			}
			resolved = filepath.VolumeName(target) + separator
			target = strings.TrimPrefix(target, filepath.VolumeName(target))
		}
		pending = append(strings.Split(target, separator), pending...)
	}
	return resolved, nil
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
	sidecar := strings.TrimSuffix(path, ".trellis") + ".trellis"
	parent, err := w.locate(filepath.Dir(sidecar))
	if !isWithin(w.root, parent) {
		return "", fmt.Errorf("%s is outside the workspace root", name)
	}
	if err != nil {
		return "", fmt.Errorf("%s cannot be resolved inside the workspace root", name)
	}
	resolved := filepath.Join(parent, filepath.Base(sidecar))
	if !InScope(w.root, resolved) {
		return "", fmt.Errorf("%s is in a hidden directory, which Trellis does not inspect", name)
	}
	if _, err := os.Lstat(resolved); err == nil {
		return resolved, nil // a contract may sit beside a folder of the same name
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
	root, err := os.OpenRoot(w.root)
	if err != nil {
		return fail("cannot open the workspace root")
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(file.Path))
	if err != nil {
		return fail("cannot open the file")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxContract+1))
	if err != nil {
		return fail("cannot read the file")
	}
	if len(raw) > maxContract {
		return fail("larger than 1 MiB")
	}
	return raw, file
}

func (w *Workspace) tests(u *unit) []Test {
	tests := []Test{}
	for _, link := range u.tests {
		if !link.quoted {
			tests = append(tests, Test{Link: link.value, State: invalid, Detail: "expected a quoted relative path"})
			continue
		}
		tests = append(tests, w.test(u.sidecar.Path, link.value))
	}
	return tests
}

func (w *Workspace) test(sidecar, link string) Test {
	t := Test{Link: link, State: outside}
	if link == "" || filepath.IsAbs(link) || filepath.VolumeName(link) != "" {
		t.State, t.Detail = invalid, "expected a quoted relative path"
		return t
	}
	path := filepath.Join(filepath.Dir(sidecar), link)
	if !isWithin(w.root, path) {
		return t
	}
	t.Path = w.rel(path)
	resolved, err := w.locate(path)
	if !isWithin(w.root, resolved) {
		return t
	}
	if err != nil {
		t.State, t.Detail = unreadable, "cannot resolve the linked path"
		return t
	}
	if t.State, t.Detail = fileState(resolved); t.State == missing {
		if _, err := os.Lstat(path); err == nil {
			t.State, t.Detail = unreadable, "broken symbolic link"
		}
	}
	return t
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
	}
	c.Source.Path = w.rel(source)
	c.Source.State, c.Source.Detail = fileState(source)
	c.Contract.Path = w.rel(path)

	shot, err := w.snapshot()
	if err != nil {
		return nil, err
	}
	c.Graph = shot.coverage(c.Contract.Path)
	unit := shot.units[path]
	var raw []byte
	if unit != nil {
		raw, c.Contract.File = unit.raw, File{Path: w.rel(path), State: present}
	} else {
		raw, c.Contract.File = w.readContract(path)
	}
	switch {
	case c.Contract.State != present:
	case !utf8.Valid(raw):
		c.Contract.State, c.Contract.Detail = unreadable, "not valid UTF-8, so the text cannot be returned exactly"
	case unit == nil:
		c.Contract.Text = string(raw)
		if _, err := parse(path, raw); err == nil {
			return nil, errors.New("files changed during inspection, retry")
		} else {
			c.Contract.State, c.Contract.Detail = invalid, err.Error()
		}
	default:
		c.Contract.Text = string(raw)
		c.Tests = append(c.Tests, w.tests(unit)...)
		w.dependencies(c, shot, unit.sidecar)
	}

	switch c.Contract.State {
	case missing:
		c.Review.Status = missing
		return c, nil
	case unreadable: // no exact text for a review ID to describe
		c.Review = SavedState{Status: unreadable, Detail: "the contract is unavailable"}
		return c, nil
	}
	c.Review, err = w.savedState(path, raw, c.Source, c.Tests)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// savedState inspects one readable contract. The bytes, source and tests are
// those that the answer already describes.
func (w *Workspace) savedState(path string, raw []byte, source File, tests []Test) (SavedState, error) {
	review := SavedReview(w.root, path)
	// The text, handles and review ID must describe the same saved bytes.
	if review == nil || (review.Raw != nil && !bytes.Equal(review.Raw, raw)) {
		return SavedState{}, errors.New("files changed during inspection, retry")
	}
	// Fingerprints follow a link that leaves the root and returns. Reporting
	// that result would reveal what the link passed through.
	if !review.Malformed && slices.ContainsFunc(tests, func(t Test) bool { return t.State == outside }) {
		return SavedState{Status: unreadable, Detail: "a linked test is outside the workspace root"}, nil
	}
	return SavedState{Status: review.Status, ID: review.ID, ContractChanged: review.ContractChanged, Detail: strings.ReplaceAll(problem(review, source, tests), w.root+string(filepath.Separator), "")}, nil
}

// problem explains an unavailable review from evidence already in the answer.
// Raw file errors can name paths outside the root.
func problem(review *Review, source File, tests []Test) string {
	if review.Status != unreadable || review.Malformed {
		return review.Detail
	}
	if source.State != present {
		return "the source is " + source.State
	}
	for _, test := range tests {
		if test.State != present {
			return fmt.Sprintf("linked test %q is %s", test.Link, test.State)
		}
	}
	return "a saved input could not be read, retry"
}

func (w *Workspace) dependencies(c *Context, shot *snapshot, target *graph.Sidecar) {
	for _, p := range target.Provides {
		item := Provided{Handle: p.Handle.String(), Description: p.Description}
		if p.SourceAnchor != nil {
			item.Source = p.SourceAnchor.Value
		}
		c.Provides = append(c.Provides, item)
	}
	for _, d := range target.Consumes {
		item := Consumed{Handle: d.Handle.String(), Description: d.Description, State: "resolved", Providers: []string{}}
		for _, path := range shot.providers(d.Handle) {
			item.Providers = append(item.Providers, w.rel(path))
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
	// Group by contract. A handle repeated in one is still one dependency.
	index := map[string]int{}
	for _, e := range shot.graph.Dependents(target) {
		contract, handle := w.rel(e.From.Path), e.Handle.String()
		i, ok := index[contract]
		if !ok {
			i = len(index)
			index[contract] = i
			if i < maxConsumers {
				c.Consumers = append(c.Consumers, Consumer{Contract: contract})
			} else {
				c.ConsumersOmitted++
			}
		}
		if i < maxConsumers && !slices.Contains(c.Consumers[i].Handles, handle) {
			c.Consumers[i].Handles = append(c.Consumers[i].Handles, handle)
		}
	}
}
