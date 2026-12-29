package lsp

import (
	"go/ast"
	goparser "go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/norlinga/trellis/internal/graph"
	"github.com/norlinga/trellis/internal/parser"
)

func entryAnchor(entry *sitter.Node, src []byte) *graph.SourceAnchor {
	if anchor := entry.ChildByFieldName("source_anchor"); anchor != nil {
		if value := anchor.ChildByFieldName("value"); value != nil {
			return graph.ParseSourceAnchor(strings.Trim(value.Utf8Text(src), `"`))
		}
	}
	return nil
}

// Resolve both the root and the target before offering a clickable file URI.
func (w *workspace) navigationTarget(path string) *protocol.DocumentUri {
	w.mu.RLock()
	root := w.rootPath
	w.mu.RUnlock()
	if root == "" || !filepath.IsAbs(path) {
		return nil
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	return ptr(protocol.DocumentUri(pathToURI(target)))
}

func (s *Server) implementation(_ *glsp.Context, params *protocol.ImplementationParams) (any, error) {
	s.mu.Lock()
	src, ok := s.open[params.TextDocument.URI]
	s.mu.Unlock()
	if !ok {
		return nil, nil
	}
	path := uriToPath(string(params.TextDocument.URI))
	site := resolveHandleAt(path, src, params.Position)
	if site == nil || site.Kind != SiteProvides {
		return nil, nil
	}
	target := s.workspace.navigationTarget(graph.SourcePathFor(path))
	if target == nil {
		return nil, nil
	}
	var pos protocol.Position
	if a := site.Anchor; a != nil {
		switch {
		case a.StartLine > 0 && a.EndLine >= a.StartLine && a.EndLine <= math.MaxInt32:
			pos.Line = uint32(a.StartLine - 1)
		case a.Kind == "symbol":
			source := uriToPath(string(*target))
			if filepath.Ext(source) == ".go" {
				pos = goSymbolPosition(source, a.Target)
			}
		}
	}
	return protocol.Location{URI: *target, Range: protocol.Range{Start: pos, End: pos}}, nil
}

// Restrict matches to declarations in the paired file. Methods on different
// receivers may share a name, in which case there is no unique jump target.
func goSymbolPosition(path, symbol string) protocol.Position {
	src, err := os.ReadFile(path)
	if err != nil {
		return protocol.Position{}
	}
	files := token.NewFileSet()
	file, err := goparser.ParseFile(files, path, src, goparser.SkipObjectResolution)
	if err != nil {
		return protocol.Position{}
	}
	name := strings.TrimPrefix(symbol, file.Name.Name+".")
	var matches []*ast.Ident
	match := func(id *ast.Ident) {
		if id.Name == name && name != "_" {
			matches = append(matches, id)
		}
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			match(d.Name)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					match(s.Name)
				case *ast.ValueSpec:
					for _, id := range s.Names {
						match(id)
					}
				}
			}
		}
	}
	if len(matches) != 1 {
		return protocol.Position{}
	}
	// Always use physical positions, even in generated files with //line directives.
	p := files.PositionFor(matches[0].Pos(), false)
	line := src[p.Offset-(p.Column-1) : p.Offset]
	return protocol.Position{Line: uint32(p.Line - 1), Character: characterColumn(line, uint(len(line)))}
}

func (s *Server) documentLinks(_ *glsp.Context, params *protocol.DocumentLinkParams) ([]protocol.DocumentLink, error) {
	s.mu.Lock()
	src, ok := s.open[params.TextDocument.URI]
	s.mu.Unlock()
	if !ok {
		return nil, nil
	}
	tree, err := parser.Parse(src)
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	dir := filepath.Dir(uriToPath(string(params.TextDocument.URI)))
	links := []protocol.DocumentLink{}
	for _, entry := range parser.Frontmatter(tree, src) {
		if entry.Key != "@test" || entry.ValueKind != "quoted_string" {
			continue
		}
		name := strings.Trim(entry.Value, `"`)
		if name == "" || filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
			continue
		}
		target := s.workspace.navigationTarget(filepath.Join(dir, name))
		if target == nil {
			continue
		}
		r := entry.ValueRange
		line := src[r.StartByte-r.StartPoint.Column : r.EndByte]
		row := uint32(r.StartPoint.Row)
		links = append(links, protocol.DocumentLink{
			Target: target,
			Range: protocol.Range{
				Start: protocol.Position{Line: row, Character: characterColumn(line, r.StartPoint.Column+1)},
				End:   protocol.Position{Line: row, Character: characterColumn(line, r.EndPoint.Column-1)},
			},
		})
	}
	return links, nil
}
