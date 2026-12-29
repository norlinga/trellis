package lsp

import (
	"os"
	"path/filepath"
	"testing"

	protocol "github.com/tliron/glsp/protocol_3_16"

	"github.com/norlinga/trellis/internal/lint"
)

func TestWorkspaceDiagnostics(t *testing.T) {
	root := t.TempDir()
	provider := filepath.Join(root, "provider.go.trellis")
	consumer := filepath.Join(root, "consumer.go.trellis")
	const saved = "Feature: Provider \"Provides a sample\"\n  Provides:\n    - Sample.run\n"
	if err := os.WriteFile(provider, []byte(saved), 0644); err != nil {
		t.Fatal(err)
	}
	w := newWorkspace()
	if err := w.load(root); err != nil {
		t.Fatal(err)
	}
	open := map[protocol.DocumentUri][]byte{
		pathToURI(consumer): []byte("Feature: Caller \"Consumes a sample\"\n  Consumes:\n    - Sample.run\n    - fmt.Println\n"),
		pathToURI(filepath.Join(t.TempDir(), "external.trellis")): []byte(saved),
	}
	checkClean := func() {
		t.Helper()
		if got := w.diagnostics(open); len(got) != 0 {
			t.Fatalf("unexpected workspace findings: %+v", got)
		}
	}
	checkClean()
	for _, text := range []string{"Feature: Provider \"Provides a sample\"\n  Provides:\n    - Sample.changed\n", "invalid syntax"} {
		open[pathToURI(provider)] = []byte(text)
		got := w.diagnostics(open)
		ds := got[consumer]
		if len(got) != 1 || len(ds) != 1 || ds[0].Code != "broken-link" || ds[0].Severity != lint.SeverityWarning || ds[0].Range.Start.Line != 3 {
			t.Fatalf("unsaved provider %q: %+v", text, got)
		}
	}
	extra := filepath.Join(root, "other.trellis")
	open[pathToURI(extra)] = []byte(saved)
	checkClean()
	delete(open, pathToURI(provider))
	got := w.diagnostics(open)
	ds := got[extra]
	if len(got) != 1 || len(ds) != 1 || ds[0].Code != "duplicate-provides" || ds[0].Severity != lint.SeverityError || ds[0].Range.Start.Line != 3 {
		t.Fatalf("expected duplicate in open file only: %+v", got)
	}
	if got := newWorkspace().diagnostics(open); len(got) != 0 {
		t.Fatalf("no root should suppress workspace diagnostics: %+v", got)
	}
}
