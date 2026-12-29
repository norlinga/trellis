package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"

	"github.com/norlinga/trellis/internal/fingerprint"
)

func TestReviewRequest(t *testing.T) {
	root := t.TempDir()
	h := &reviewHandler{Handler: &protocol.Handler{}, server: New()}
	h.SetInitialized(true)
	if err := h.server.workspace.load(root); err != nil {
		t.Fatal(err)
	}
	if _, known, _, _ := h.Handle(&glsp.Context{Method: "other"}); known {
		t.Fatal("non-review method intercepted")
	}
	if _, known, valid, _ := h.Handle(&glsp.Context{Method: "trellis/reviewStatus", Params: json.RawMessage(`{"uri":"relative"}`)}); !known || valid {
		t.Fatal("expected invalid parameters")
	}
	request := func(path string) *reviewStatus {
		t.Helper()
		params, err := json.Marshal(map[string]string{"uri": pathToURI(path)})
		if err != nil {
			t.Fatal(err)
		}
		result, known, valid, err := h.Handle(&glsp.Context{Method: "trellis/reviewStatus", Params: params})
		if err != nil || !known || !valid {
			t.Fatalf("request: %v, %v, %v", known, valid, err)
		}
		if result == nil {
			return nil
		}
		return result.(*reviewStatus)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	source := filepath.Join(root, "sample.go")
	path := source + ".trellis"
	first := filepath.Join(root, "test one.go")
	second := filepath.Join(root, "second.go")
	if request(path) != nil {
		t.Fatal("missing sidecar")
	}
	write(source, "source")
	write(path, "@test: \"test one.go\"\n@test: \"second.go\"\n"+fixtureSrc)
	write(first, "one")
	if r := request(path); r == nil || r.Status != "unavailable" || r.ReviewID != "" || r.Detail == "" || r.Tests == nil || r.Missing != pathToURI(second) {
		t.Fatalf("missing test: %+v", r)
	}
	write(second, "two")
	if r := request(path); r == nil || r.Status != "untracked" || !slices.Equal(r.Tests, []string{pathToURI(first), pathToURI(second)}) {
		t.Fatalf("untracked: %+v", r)
	}
	state, err := fingerprint.InspectWithin(path, root)
	if err != nil {
		t.Fatal(err)
	}
	if r := request(path); r == nil || r.ReviewID == "" || r.ReviewID != state.ReviewID() {
		t.Fatalf("missing or mismatched review ID: %+v", r)
	}
	baseline, err := state.Render("initial review")
	if err != nil {
		t.Fatal(err)
	}
	write(path, string(baseline))
	h.server.track(pathToURI(path), []byte("unsaved changes"))
	if r := request(path); r == nil || r.Status != "current" {
		t.Fatalf("saved: %+v", r)
	}
	write(first, "changed")
	if r := request(path); r == nil || r.Status != "verification changed" {
		t.Fatalf("drift: %+v", r)
	}
	if r := request(path); r.ContractChanged {
		t.Fatal("test change reported as a contract change")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != string(baseline) {
		t.Fatal("baseline modified")
	}
	write(path, string(baseline)+"\n# New terms\n")
	if r := request(path); r == nil || !r.ContractChanged {
		t.Fatalf("contract change not reported: %+v", r)
	}
}

func TestSavedReviewBoundaries(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	path := filepath.Join(outside, "external.go.trellis")
	if err := os.WriteFile(path, []byte(fixtureSrc), 0600); err != nil {
		t.Fatal(err)
	}
	if savedReview(root, path) != nil {
		t.Fatal("accepted external path")
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip(err)
	}
	if savedReview(root, filepath.Join(link, filepath.Base(path))) != nil {
		t.Fatal("accepted symlink to external folder")
	}
	source := filepath.Join(root, "local.go")
	if err := os.WriteFile(source, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source+".trellis", []byte("@test: \"link/external.go.trellis\"\n"+fixtureSrc), 0600); err != nil {
		t.Fatal(err)
	}
	if r := savedReview(root, source+".trellis"); r == nil || r.Status != "unavailable" || len(r.Tests) != 0 {
		t.Fatalf("external test: %+v", r)
	}
}
