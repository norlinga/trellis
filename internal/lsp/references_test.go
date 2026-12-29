package lsp

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	protocol "github.com/tliron/glsp/protocol_3_16"
)

func TestReferences(t *testing.T) {
	root := t.TempDir()
	uri := func(file string) protocol.DocumentUri {
		return protocol.DocumentUri(pathToURI(filepath.Join(root, file+".trellis")))
	}
	const header = "Feature: Sample\n  \"Use Sample.create.\"\n"
	const provider = header + "  Provides:\n    - Sample.create @source(\"line:10\")\n"
	const consumer = header + "  Consumes:\n    - Sample.create(x) -> Result\n    - Sample.Create\n"
	for file, data := range map[string]string{"a": provider, "b": consumer, "c": consumer} {
		if err := os.WriteFile(filepath.Join(root, file+".trellis"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	if err := s.workspace.load(root); err != nil {
		t.Fatal(err)
	}
	s.track(uri("a"), []byte(provider))
	s.track(uri("c"), []byte(header+"  Consumes:\n    - Other.name\n"))
	s.track(uri("d"), []byte(consumer))

	location := func(file string) protocol.Location {
		return protocol.Location{URI: uri(file), Range: protocol.Range{
			Start: protocol.Position{Line: 3, Character: 6},
			End:   protocol.Position{Line: 3, Character: 19},
		}}
	}
	for _, tc := range []struct {
		name, file string
		line       uint32
		include    bool
		want       []protocol.Location
	}{
		{"from provider", "a", 3, false, []protocol.Location{location("b"), location("d")}},
		{"from consumer including declaration", "d", 3, true, []protocol.Location{location("a"), location("b"), location("d")}},
		{"prose", "a", 1, true, nil},
		{"closed", "b", 3, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var params protocol.ReferenceParams
			params.TextDocument.URI = uri(tc.file)
			params.Position = protocol.Position{Line: tc.line, Character: 8}
			params.Context.IncludeDeclaration = tc.include
			got, err := s.references(nil, &params)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("references = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}
