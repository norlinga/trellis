package lsp

import (
	"sort"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"

	"github.com/norlinga/trellis/internal/parser"
)

func (s *Server) references(_ *glsp.Context, params *protocol.ReferenceParams) ([]protocol.Location, error) {
	// track replaces buffers wholesale, so a shallow snapshot is sufficient.
	s.mu.Lock()
	src, ok := s.open[params.TextDocument.URI]
	open := make(map[string][]byte, len(s.open))
	for uri, buf := range s.open {
		open[uriToPath(string(uri))] = buf
	}
	s.mu.Unlock()
	if !ok {
		return nil, nil
	}
	site := resolveHandleAt(uriToPath(string(params.TextDocument.URI)), src, params.Position)
	if site == nil {
		return nil, nil
	}

	var locations []protocol.Location
	collect := func(sites []HandleSite) {
		for _, hit := range sites {
			if hit.Handle != site.Handle || (hit.Kind == SiteProvides && !params.Context.IncludeDeclaration) {
				continue
			}
			locations = append(locations, protocol.Location{
				URI:   protocol.DocumentUri(pathToURI(hit.Path)),
				Range: hit.HandleRange,
			})
		}
	}

	s.workspace.mu.RLock()
	for path, sites := range s.workspace.sites {
		if _, shadowed := open[path]; !shadowed {
			collect(sites)
		}
	}
	s.workspace.mu.RUnlock()

	for path, buf := range open {
		tree, err := parser.Parse(buf)
		if err != nil {
			continue
		}
		collect(walkHandleSites(tree.RootNode(), buf, path))
		tree.Close()
	}
	// Each file's sites already follow source order.
	sort.SliceStable(locations, func(i, j int) bool {
		return locations[i].URI < locations[j].URI
	})
	return locations, nil
}
