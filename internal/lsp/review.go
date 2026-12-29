package lsp

import (
	"encoding/json"
	"net/url"
	"path/filepath"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"

	"github.com/norlinga/trellis/internal/evidence"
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

// savedReview adapts the shared inspection to editor URIs.
func savedReview(root, path string) *reviewStatus {
	r := evidence.SavedReview(root, path)
	if r == nil {
		return nil
	}
	result := &reviewStatus{Status: r.Status, ReviewID: r.ID, ContractChanged: r.ContractChanged, Detail: r.Detail, Tests: make([]string, 0, len(r.Tests))}
	if r.Missing != "" {
		result.Missing = pathToURI(r.Missing)
	}
	for _, test := range r.Tests {
		result.Tests = append(result.Tests, pathToURI(test))
	}
	return result
}
