package lint

import (
	"github.com/norlinga/trellis/internal/parser"
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// extractFrontmatter walks every `frontmatter_entry` in the file and
// returns a map from key (with the leading `@`) to its raw value text.
//
// "Raw value text" means whatever appears on the right of the colon,
// trimmed of surrounding whitespace. Quoted strings retain their quotes;
// callers that want the inner text should call unquote (decision #5: no
// escapes, so substring-stripping the bookend `"` is sufficient).
//
// Unlike extractOverrides this is unfiltered: every frontmatter key the
// grammar accepts ends up in the map, including `@allow-*` keys that are
// also exposed via the typed Overrides field. Callers that want
// overrides specifically should keep using HasOverride for the intent
// signal; this map is for rules that need the raw frontmatter values
// (policy enforcement reading `@layer:` and `@stability:`, drift rules,
// future ownership-aware diagnostics).
//
// Single-value rules use the last occurrence. Use parser.Frontmatter
// directly for repeatable fields such as @test.
func extractFrontmatter(tree *sitter.Tree, src []byte) map[string]string {
	out := map[string]string{}
	for _, entry := range parser.Frontmatter(tree, src) {
		out[entry.Key] = entry.Value
	}
	return out
}

// FrontmatterValue returns the raw value for key, with surrounding double
// quotes stripped for quoted-string values. Empty string when the key is
// absent.
//
// "Raw" here strips quotes but does not interpret list values (`[a, b]`
// stays as `[a, b]`). Callers that need to interpret list-shaped values
// — `@composition: [Trait1, Trait2]` — should parse the result themselves.
func (f *File) FrontmatterValue(key string) string {
	if f == nil || f.Frontmatter == nil {
		return ""
	}
	v := f.Frontmatter[key]
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		return v[1 : len(v)-1]
	}
	return v
}
