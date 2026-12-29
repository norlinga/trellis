package lsp

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"

	"github.com/norlinga/trellis/internal/fingerprint"
)

type reviewHandler struct {
	*protocol.Handler
	server *Server
}

type reviewStatus struct {
	ReviewID string   `json:"reviewID,omitempty"`
	Status   string   `json:"status"`
	Tests    []string `json:"tests"`
	Missing  string   `json:"missing,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	// Lets the editor reject a mismatched decision before asking for a reason.
	ContractChanged bool `json:"contractChanged,omitempty"`
}

func (h *reviewHandler) Handle(ctx *glsp.Context) (any, bool, bool, error) {
	if ctx.Method == "trellis/workspaceSummary" && h.IsInitialized() {
		w := h.server.workspace
		w.mu.RLock()
		root := w.rootPath
		w.mu.RUnlock()
		report, err := summarize(root)
		return report, true, true, err
	}
	if ctx.Method != "trellis/reviewStatus" || !h.IsInitialized() {
		return h.Handler.Handle(ctx)
	}
	var params struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(ctx.Params, &params); err != nil {
		return nil, true, false, err
	}
	u, err := url.Parse(params.URI)
	if err != nil || u.Scheme != "file" || u.Host != "" || !filepath.IsAbs(u.Path) {
		return nil, true, false, nil
	}
	w := h.server.workspace
	w.mu.RLock()
	root := w.rootPath
	w.mu.RUnlock()
	status := savedReview(root, filepath.Clean(u.Path))
	if status == nil {
		return nil, true, true, nil
	}
	return status, true, true, nil
}

func unavailable(err error) *reviewStatus {
	return &reviewStatus{Status: "unavailable", Tests: []string{}, Detail: err.Error()}
}

func savedReview(root, path string) *reviewStatus {
	if !inWorkspace(root, path) {
		return nil
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return unavailable(err)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return unavailable(err)
	}
	// InspectWithin checks linked tests and rejects symlink leaves. Check
	// parent directories too, before reading the sidecar or paired source.
	if !inWorkspace(base, resolved) {
		return nil
	}
	state, err := fingerprint.InspectWithin(path, root)
	if err != nil {
		result := unavailable(err)
		// A first inspection can fail before we have a list of linked tests.
		// Watch the missing local input so creating it can repair the display.
		var pe *os.PathError
		if errors.Is(err, os.ErrNotExist) && errors.As(err, &pe) {
			if rel, e := filepath.Rel(base, pe.Path); e == nil && filepath.IsLocal(rel) {
				result.Missing = pathToURI(filepath.Join(root, rel))
			}
		}
		return result
	}
	result := &reviewStatus{Status: state.Status(), ReviewID: state.ReviewID(), ContractChanged: state.ContractChanged(), Tests: make([]string, 0, len(state.Tests))}
	for _, test := range state.Tests {
		result.Tests = append(result.Tests, pathToURI(filepath.Join(filepath.Dir(path), test)))
	}
	return result
}
