package lsp

import (
	"os"
	"path/filepath"
	"testing"

	protocol "github.com/tliron/glsp/protocol_3_16"
)

func TestImplementation(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sample.go")
	s := New()
	if err := s.workspace.load(root); err != nil {
		t.Fatal(err)
	}
	var params protocol.ImplementationParams
	params.TextDocument.URI = protocol.DocumentUri(pathToURI(path + ".trellis"))
	s.track(params.TextDocument.URI, []byte(`Feature: Sample "A short summary."
  Provides:
    - Sample.create @source("line:2-3")
    - Sample.read @source("line:3")
    - Sample.update @source("label:Update")
    - Sample.delete
  Consumes:
    - Other.read
`))
	params.Position = protocol.Position{Line: 2, Character: 8}
	if got, err := s.implementation(nil, &params); err != nil || got != nil {
		t.Fatalf("missing source gave %v, %v", got, err)
	}
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[uint32]uint32{2: 1, 3: 2, 4: 0, 5: 0} {
		params.Position.Line = line
		got, err := s.implementation(nil, &params)
		pos := protocol.Position{Line: want}
		expected := protocol.Location{URI: protocol.DocumentUri(pathToURI(path)), Range: protocol.Range{Start: pos, End: pos}}
		if err != nil || got != expected {
			t.Fatalf("line %d: got %v, %v, want %v", line, got, err, expected)
		}
	}
	params.Position.Line = 7
	if got, err := s.implementation(nil, &params); err != nil || got != nil {
		t.Fatalf("consumer gave %v, %v", got, err)
	}
}

func TestDocumentLinks(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "project")
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(root, "shared.go"), filepath.Join(sub, "😀 test.go"), filepath.Join(dir, "outside.go")} {
		if err := os.WriteFile(name, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(dir, filepath.Join(sub, "escape")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	s := New()
	var params protocol.DocumentLinkParams
	params.TextDocument.URI = protocol.DocumentUri(pathToURI(filepath.Join(sub, "sample.go.trellis")))
	s.track(params.TextDocument.URI, []byte(`@test: "../shared.go"
@test: "escape/outside.go"
@test: "😀 test.go"
@test: "../../outside.go"
@test: "missing.go"
@test: ".."
@test: "`+filepath.Join(root, "shared.go")+`"
@test: Unquoted

Feature: Sample "A short summary."
  Provides:
    - Sample.create
`))
	if links, err := s.documentLinks(nil, &params); err != nil || len(links) != 0 {
		t.Fatalf("rootless links: %v, %v", links, err)
	}
	if err := s.workspace.load(root); err != nil {
		t.Fatal(err)
	}
	links, err := s.documentLinks(nil, &params)
	if err != nil || len(links) != 2 {
		t.Fatalf("links: %v, %v", links, err)
	}
	for i, want := range []struct {
		file     string
		row, end uint32
	}{{filepath.Join(root, "shared.go"), 0, 20}, {filepath.Join(sub, "😀 test.go"), 2, 18}} {
		link := links[i]
		wantRange := protocol.Range{Start: protocol.Position{Line: want.row, Character: 8}, End: protocol.Position{Line: want.row, Character: want.end}}
		if link.Target == nil || string(*link.Target) != pathToURI(want.file) || link.Range != wantRange {
			t.Errorf("link %d: got %v, want %s at %v", i, link, want.file, wantRange)
		}
	}
}

func TestGoSymbolImplementation(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "parser.go")
	const source = `package parser
//line generated.go:101
func Parse() { var Count int; _ = Count }
type Reader struct{}
func (Reader) Open() {}
func (Reader) Close() {}
func (Writer) Close() {}
var Count int
const 名, Limit = 1, 2
`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	s := New()
	if err := s.workspace.load(root); err != nil {
		t.Fatal(err)
	}
	var params protocol.ImplementationParams
	params.TextDocument.URI = protocol.DocumentUri(pathToURI(path + ".trellis"))
	params.Position = protocol.Position{Line: 2, Character: 8}
	check := func(symbol string, line, column uint32) {
		t.Helper()
		s.track(params.TextDocument.URI, []byte(`Feature: Sample "A short summary."
  Provides:
    - parser.Parse @source("symbol:`+symbol+`")
`))
		got, err := s.implementation(nil, &params)
		pos := protocol.Position{Line: line, Character: column}
		want := protocol.Location{URI: protocol.DocumentUri(pathToURI(path)), Range: protocol.Range{Start: pos, End: pos}}
		if err != nil || got != want {
			t.Errorf("%s: got %v, %v, want %v", symbol, got, err, want)
		}
	}
	check("Parse", 2, 5)
	check("parser.Parse", 2, 5)
	check("Reader", 3, 5)
	check("Open", 4, 14)
	check("Close", 0, 0)
	check("Count", 7, 4)
	check("Limit", 8, 9)
	check("parse", 0, 0)
	check("other.Parse", 0, 0)
	if err := os.WriteFile(path, []byte(source+"func ("), 0600); err != nil {
		t.Fatal(err)
	}
	check("Parse", 0, 0)
}
