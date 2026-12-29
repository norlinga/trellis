// Package fingerprint compares reviewed bytes with a sidecar and its evidence.
package fingerprint

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/norlinga/trellis/internal/parser"
)

const (
	source       = "@source-hash"
	contract     = "@contract-hash"
	verification = "@verification-hash"
	note         = "@reconciliation"
)

var fields = []string{source, contract, verification}

type span struct{ start, end uint }

type State struct {
	Path            string
	Tests           []string
	Raw             []byte
	stored, current map[string]string
	values          map[string]span
}

// Digest is the form in which a sidecar stores a hash.
func Digest(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

// reader opens files through an os.Root. A folder replaced by a symlink after
// a path check therefore cannot redirect a read outside the inspection root.
type reader struct {
	name, base string
	root       *os.Root
}

// RealDir returns the absolute folder that the operating system opens for dir.
// filepath.Abs cannot do this, because it cleans link/.. and the logical
// working directory from PWD before it follows any link.
func RealDir(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		dir = cwd + string(filepath.Separator) + dir
	}
	return filepath.EvalSymlinks(dir)
}

func newReader(root string) (*reader, error) {
	base, err := RealDir(root)
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	return &reader{name: root, base: base, root: r}, nil
}

func (r *reader) open(path, expected string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: expected a regular %s", path, expected)
	}
	// Split keeps link/.. intact, so this is the file that Lstat examined.
	dir, name := filepath.Split(path)
	parent, err := RealDir(dir)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(r.base, filepath.Join(parent, name))
	if err != nil || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("%s: outside %s", path, r.name)
	}
	f, err := r.root.Open(rel)
	var pe *os.PathError
	if errors.As(err, &pe) {
		return nil, &os.PathError{Op: "open", Path: path, Err: pe.Err}
	}
	return f, err
}

func (r *reader) digest(path string) (string, error) {
	f, err := r.open(path, "file")
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil)), nil
}

// MalformedError reports a sidecar whose own text cannot be inspected, as
// opposed to a source or test that could not be read.
type MalformedError struct {
	Path string
	Err  error
}

func (e *MalformedError) Error() string { return fmt.Sprintf("%s: %v", e.Path, e.Err) }
func (e *MalformedError) Unwrap() error { return e.Err }

// InspectWithin accepts test links relative to the sidecar inside root.
func InspectWithin(path, root string) (*State, error) {
	if !strings.HasSuffix(path, ".trellis") {
		return nil, fmt.Errorf("%s: expected a sidecar", path)
	}
	files, err := newReader(root)
	if err != nil {
		return nil, err
	}
	defer files.root.Close()
	f, err := files.open(path, "sidecar")
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		return nil, err
	}
	return Inspect(path, raw, func(test string) (string, error) {
		if test == "" {
			return files.digest(strings.TrimSuffix(path, ".trellis"))
		}
		full, err := filepath.Abs(filepath.Join(filepath.Dir(path), test))
		if err != nil {
			return "", err
		}
		resolved, err := filepath.EvalSymlinks(full)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(files.base, resolved)
		if err != nil || !filepath.IsLocal(rel) {
			return "", fmt.Errorf("%s: test %q outside %s", path, test, root)
		}
		return files.digest(resolved)
	})
}

// Inspect compares sidecar text with inputs from any store. The sum function
// returns the digest of a linked test, or of the source if test is empty.
func Inspect(path string, raw []byte, sum func(test string) (string, error)) (*State, error) {
	s := &State{Path: path, Raw: raw, stored: map[string]string{}, current: map[string]string{}, values: map[string]span{}}
	err := s.parse()
	if err != nil {
		return nil, &MalformedError{Path: path, Err: err}
	}
	if s.current[source], err = sum(""); err != nil {
		return nil, err
	}
	if len(s.Tests) > 0 {
		var tests strings.Builder
		for _, name := range s.Tests {
			value, err := sum(name)
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(&tests, "%s%c%s\n", name, 0, value)
		}
		s.current[verification] = Digest([]byte(tests.String()))
	}
	return s, nil
}

func (s *State) parse() error {
	tree, err := parser.Parse(s.Raw)
	if err != nil {
		return err
	}
	defer tree.Close()
	if tree.RootNode().HasError() {
		return fmt.Errorf("invalid Trellis syntax")
	}
	var body bytes.Buffer
	var prev uint
	for _, entry := range parser.Frontmatter(tree, s.Raw) {
		key, v := entry.Key, entry.Value
		switch key {
		case "@test":
			name := strings.Trim(v, "\"")
			if entry.ValueKind != "quoted_string" || name == "" || filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
				return fmt.Errorf("expected a quoted relative @test path")
			}
			s.Tests = append(s.Tests, name)
			continue
		case source, contract, verification, note, "@reviewed":
		default:
			continue
		}
		if _, ok := s.values[key]; ok {
			return fmt.Errorf("duplicate %s", key)
		}
		s.values[key] = span{entry.ValueRange.StartByte, entry.ValueRange.EndByte}
		if key != note && key != "@reviewed" {
			sum := strings.Trim(v, "\"")
			b, err := hex.DecodeString(strings.TrimPrefix(sum, "sha256:"))
			if err != nil || len(b) != 32 || !strings.HasPrefix(sum, "sha256:") {
				return fmt.Errorf("invalid %s", key)
			}
			s.stored[key] = sum
		}
		start := uint(bytes.LastIndexByte(s.Raw[:entry.Range.StartByte], '\n') + 1)
		body.Write(s.Raw[prev:start])
		prev = entry.Range.EndByte
		if n := bytes.IndexByte(s.Raw[prev:], '\n'); n >= 0 {
			prev += uint(n + 1)
		}
	}
	body.Write(s.Raw[prev:])
	s.current[contract] = Digest(body.Bytes())
	return nil
}

// ReviewID identifies exactly what a reviewer inspected, including metadata
// omitted from the contract digest. Exclude paths so the editor and CLI can
// inspect the same file by absolute and relative names.
func (s *State) ReviewID() string {
	return Digest([]byte(strings.Join([]string{
		Digest(s.Raw), s.current[source], s.current[contract], s.current[verification],
	}, "\n")))
}

func (s *State) ContractChanged() bool {
	return s.stored[contract] != "" && s.stored[contract] != s.current[contract]
}
func (s *State) Status() string {
	if len(s.stored) == 0 {
		return "untracked"
	}
	var changes []string
	for _, k := range fields {
		if s.stored[k] != s.current[k] {
			changes = append(changes, strings.TrimSuffix(k[1:], "-hash"))
		}
	}
	if len(changes) == 0 {
		return "current"
	}
	return strings.Join(changes, ", ") + " changed"
}

// Render preserves authored text and changes only reconciliation metadata.
func (s *State) Render(reason string) ([]byte, error) {
	if strings.TrimSpace(reason) == "" || strings.ContainsAny(reason, "\"\r\n\x00") {
		return nil, fmt.Errorf("expected a nonempty single-line reason without double quotes")
	}
	var prefix strings.Builder
	type edit struct {
		span
		text string
	}
	var edits []edit
	for _, k := range []string{source, contract, verification, note} {
		v := s.current[k]
		if k == note {
			v = reason
		}
		r, ok := s.values[k]
		if v == "" {
			if ok { // Remove the old hash when the last test link goes away.
				r.start = uint(bytes.LastIndexByte(s.Raw[:r.start], '\n') + 1)
				r.end += uint(bytes.IndexByte(s.Raw[r.end:], '\n') + 1)
				edits = append(edits, edit{r, ""})
			}
			continue
		}
		quoted := "\"" + v + "\""
		if ok {
			edits = append(edits, edit{r, quoted})
		} else {
			fmt.Fprintf(&prefix, "%s: %s\n", k, quoted)
		}
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var pos uint
	for _, e := range edits {
		prefix.Write(s.Raw[pos:e.start])
		prefix.WriteString(e.text)
		pos = e.end
	}
	prefix.Write(s.Raw[pos:])
	return []byte(prefix.String()), nil
}

// SameInputs compares the files read during two inspections.
func (s *State) SameInputs(other *State) bool { return maps.Equal(s.current, other.current) }
