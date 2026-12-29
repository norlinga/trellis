// Package changes compares contracts with a Git revision. It reads Git objects
// and leaves the reading of current contracts, and all output, to its callers.
package changes

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/norlinga/trellis/internal/graph"
	"github.com/norlinga/trellis/internal/parser"
)

// Sections lists the parts of a contract in report order.
var Sections = []string{"Feature", "Summary", "Metadata", "Provides", "Consumes", "Invariants", "OutOfScope", "Scenarios"}

// Kinds of change to a file.
const (
	Added   = "added"
	Removed = "removed"
	Changed = "changed"
)

// Contract is one version of a sidecar, split into the parts that a review
// compares. Names are relative to the compared folder and use slashes.
type Contract struct {
	Sidecar      *graph.Sidecar
	Entries      map[string][]string // by section
	Tests        []string
	Note         string   // the reconciliation decision, as written
	Fingerprints []string // the hash fields that are present
}

// Parse reads one sidecar. The name places its test links and its handles.
func Parse(name string, data []byte) (*Contract, error) {
	view := &Contract{}
	tree, err := parser.Parse(data)
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	root := tree.RootNode()
	if root.HasError() {
		return nil, fmt.Errorf("%s: invalid sidecar", name)
	}
	sc, err := graph.Extract(tree, data, name)
	if err != nil {
		return nil, err
	}
	view.Sidecar = sc
	view.Entries = map[string][]string{"Feature": {sc.FeatureName}, "Summary": {sc.FeatureSummary}}
	if fm := root.ChildByFieldName("frontmatter"); fm != nil {
		for i := uint(0); i < fm.NamedChildCount(); i++ {
			entry := fm.NamedChild(i)
			if entry.Kind() != "frontmatter_entry" {
				continue
			}
			key := entry.ChildByFieldName("key").Utf8Text(data)
			value := entry.ChildByFieldName("value").Utf8Text(data)
			switch key {
			case "@reviewed":
				continue
			case "@source-hash", "@contract-hash", "@verification-hash":
				view.Fingerprints = append(view.Fingerprints, key)
				continue
			case "@reconciliation":
				view.Note = value
				continue
			case "@test":
				test := strings.Trim(value, "\"")
				if test != "" && !filepath.IsAbs(test) {
					view.Tests = append(view.Tests, path.Join(path.Dir(name), filepath.ToSlash(test)))
				}
			}
			view.Entries["Metadata"] = append(view.Entries["Metadata"], entry.Utf8Text(data))
		}
	}
	feature := root.ChildByFieldName("feature")
	for i := uint(0); i < feature.NamedChildCount(); i++ {
		block := feature.NamedChild(i)
		switch block.Kind() {
		case "scenario_block":
			// Compare whole scenarios so that changing step order remains visible.
			var lines []string
			for _, line := range strings.Split(block.Utf8Text(data), "\n") {
				if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
					lines = append(lines, line)
				}
			}
			view.Entries["Scenarios"] = append(view.Entries["Scenarios"], strings.Join(lines, "\n      "))
		case "provides_block", "consumes_block", "invariants_block", "out_of_scope_block":
			section := strings.TrimSuffix(block.Child(0).Utf8Text(data), ":")
			for j := uint(0); j < block.NamedChildCount(); j++ {
				entry := block.NamedChild(j)
				if entry.Kind() != "comment" {
					view.Entries[section] = append(view.Entries[section], strings.TrimSpace(strings.TrimPrefix(entry.Utf8Text(data), "-")))
				}
			}
		}
	}
	return view, nil
}

// Delta holds the entries of one section that only one version contains.
type Delta struct {
	Section        string
	Removed, Added []string
}

// Compare preserves duplicates, but ignores the order of independent
// declarations. Either version can be nil.
func Compare(before, after *Contract) []Delta {
	var deltas []Delta
	for _, section := range Sections {
		var a, b []string
		if before != nil {
			a = before.Entries[section]
		}
		if after != nil {
			b = after.Entries[section]
		}
		d := Delta{Section: section, Removed: without(a, b), Added: without(b, a)}
		if len(d.Removed)+len(d.Added) > 0 {
			deltas = append(deltas, d)
		}
	}
	return deltas
}

// without returns the items of a that b does not match one for one.
func without(a, b []string) []string {
	surplus := map[string]int{}
	for _, item := range a {
		surplus[item]++
	}
	for _, item := range b {
		surplus[item]--
	}
	var out []string
	for _, item := range a {
		if surplus[item] > 0 {
			out = append(out, item)
			surplus[item]--
		}
	}
	return out
}

// Baseline is one Git revision of a folder.
type Baseline struct {
	Commit     string // empty if the revision names a tree
	Submodules []string
	dir        string
	offline    bool
	tree       string
	objects    map[string]string // object ID by name, regular files only
	links      map[string]string // object ID by name, tracked symlinks
	targets    map[string][]byte // link text by name, read on first use
	folders    map[string]bool
	changed    map[string]bool // set by CompareWorkingTree
}

// Open resolves base and lists its files. It does not read the index or the
// working tree. With offline set, Git does not fetch objects that a partial
// clone lacks.
func Open(dir, base string, offline bool) (*Baseline, error) {
	b := &Baseline{dir: dir, offline: offline, objects: map[string]string{}, links: map[string]string{}, folders: map[string]bool{".": true}, changed: map[string]bool{}}
	rev, err := b.git(nil, "rev-parse", "--verify", "--end-of-options", base+"^{tree}")
	if err != nil {
		return nil, err
	}
	b.tree = strings.TrimSpace(string(rev))
	if commit, err := b.git(nil, "rev-parse", "--verify", "--quiet", "--end-of-options", base+"^{commit}"); err == nil {
		b.Commit = strings.TrimSpace(string(commit))
	}
	listing, err := b.git(nil, "ls-tree", "-rz", "--end-of-options", b.tree)
	if err != nil {
		return nil, err
	}
	for _, record := range bytes.Split(listing, []byte{0}) {
		header, file, ok := bytes.Cut(record, []byte{'\t'})
		if !ok {
			continue
		}
		name, id := string(file), strings.Fields(string(header))[2]
		for dir := path.Dir(name); !b.folders[dir]; dir = path.Dir(dir) {
			b.folders[dir] = true
		}
		switch string(header[:3]) {
		case "100":
			b.objects[name] = id
		case "120":
			b.links[name] = id
		case "160":
			b.Submodules = append(b.Submodules, name)
		}
	}
	return b, nil
}

// InWorkTree reports whether Git places the folder in its working tree. The
// core.worktree setting can name an unrelated one.
func (b *Baseline) InWorkTree() bool {
	out, err := b.git(nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(filepath.FromSlash(strings.TrimSuffix(string(out), "\n")), b.dir)
	return err == nil && filepath.IsLocal(rel)
}

// CompareWorkingTree lets Git find changed files for Change. Git applies its
// index flags, conversions and filters.
func (b *Baseline) CompareWorkingTree() error {
	names, err := b.git(nil, "diff", "--no-ext-diff", "--no-renames", "--relative", "--name-only", "-z", b.tree, "--", ".")
	if err != nil {
		return err
	}
	for _, name := range strings.Split(string(names), "\x00") {
		b.changed[name] = true
	}
	return nil
}

func (b *Baseline) git(input io.Reader, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = b.dir
	cmd.Stdin = input
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	if b.offline {
		cmd.Env = append(cmd.Env, "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	}
	out, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok {
		return nil, fmt.Errorf("git %s: %s (%w)", args[0], strings.TrimSpace(string(exit.Stderr)), err)
	}
	return out, err
}

// Contracts returns the sidecars of the revision, without hidden folders.
func (b *Baseline) Contracts() (map[string][]byte, error) {
	var names []string
	for name := range b.objects {
		if strings.HasSuffix(name, ".trellis") && !strings.Contains(path.Dir("/"+name), "/.") {
			names = append(names, name)
		}
	}
	return b.Read(names)
}

// Read returns the content of files in the revision and omits absent names.
// It reads all blobs in one batch, without a checkout.
func (b *Baseline) Read(names []string) (map[string][]byte, error) {
	return b.read(names, b.objects)
}

func (b *Baseline) read(names []string, objects map[string]string) (map[string][]byte, error) {
	var ids strings.Builder
	var found []string
	for _, name := range names {
		if id, ok := objects[name]; ok {
			found = append(found, name)
			fmt.Fprintln(&ids, id)
		}
	}
	files := map[string][]byte{}
	if len(found) == 0 {
		return files, nil
	}
	data, err := b.git(strings.NewReader(ids.String()), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	reader := bufio.NewReader(bytes.NewReader(data))
	for _, name := range found {
		header, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(header, " missing\n") {
			return nil, fmt.Errorf("%s: this clone lacks its content in the revision, fetch it first", name)
		}
		var id, kind string
		var size int
		if _, err := fmt.Sscanln(header, &id, &kind, &size); err != nil {
			return nil, fmt.Errorf("git cat-file: cannot read %s: %w", name, err)
		}
		blob := make([]byte, size+1)
		if _, err := io.ReadFull(reader, blob); err != nil {
			return nil, err
		}
		files[name] = blob[:size]
	}
	return files, nil
}

// Change reports what CompareWorkingTree found for a file. It returns an empty
// string if the file is the same or absent from both.
func (b *Baseline) Change(name string) (string, error) {
	_, err := os.Lstat(filepath.Join(b.dir, filepath.FromSlash(name)))
	switch {
	case os.IsNotExist(err):
		if b.Has(name) {
			return Removed, nil
		}
	case err != nil:
		return "", err
	case !b.Has(name):
		return Added, nil
	case b.changed[name]:
		return Changed, nil
	}
	return "", nil
}

// Has reports whether the revision holds a file or symlink of this name.
func (b *Baseline) Has(name string) bool { return b.objects[name] != "" || b.links[name] != "" }

// Same compares content with the exact bytes of a file in the revision.
func (b *Baseline) Same(name string, content io.Reader, size int64) (bool, error) {
	id := b.objects[name]
	h := sha1.New() // Git names objects with it, so nothing here relies on its strength
	if len(id) == sha256.Size*2 {
		h = sha256.New()
	}
	fmt.Fprintf(h, "blob %d\x00", size)
	if _, err := io.Copy(h, content); err != nil {
		return false, err
	}
	return hex.EncodeToString(h.Sum(nil)) == id, nil
}

// IsLink reports whether the revision holds a symlink of this name.
func (b *Baseline) IsLink(name string) bool { return b.links[name] != "" }

// Kind is what a name leads to in the revision.
type Kind int

const (
	Absent Kind = iota
	Regular
	Folder
	Submodule // content that this repository does not hold
	Outside   // a link that leaves the compared folder
)

// Resolve follows the symlinks that the revision holds, as the file system did
// when it was checked out. It returns the final name.
func (b *Baseline) Resolve(name string) (string, Kind, error) {
	if len(b.links) > 0 && b.targets == nil {
		data, err := b.read(slices.Collect(maps.Keys(b.links)), b.links)
		if err != nil {
			return "", Absent, err
		}
		b.targets = data
	}
	at := "."
	pending := strings.Split(name, "/")
	for followed := 0; len(pending) > 0; {
		part := pending[0]
		pending = pending[1:]
		if part == "" || part == "." {
			continue
		}
		next := path.Join(at, part)
		if next == ".." || strings.HasPrefix(next, "../") {
			return "", Outside, nil
		}
		if target, ok := b.targets[next]; ok {
			if followed++; followed > 100 {
				return "", Absent, nil
			}
			if path.IsAbs(string(target)) {
				return "", Outside, nil
			}
			pending = append(strings.Split(string(target), "/"), pending...)
			continue
		}
		if slices.Contains(b.Submodules, next) {
			return next, Submodule, nil
		}
		if at = next; b.objects[at] != "" && len(pending) == 0 {
			return at, Regular, nil
		}
		if !b.folders[at] {
			return at, Absent, nil
		}
	}
	return at, Folder, nil
}
