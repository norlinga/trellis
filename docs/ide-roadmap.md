# Local IDE roadmap

Use this file to resume work alongside the [editor guide](../editors/vscode/README.md)
and the [longer-term product exploration](agent-services.md). Versions describe
local tooling. From 0.7 they describe the MCP server. The editor extension stays at 0.6. The sidecar format has its own version.
See the [0.6 completion and MCP handoff](0.6-handoff.md) before starting 0.7.

| Stage | Scope |
|---|---|
| 0.2 | Shipped local packaging, F5 development, references and file watching |
| 0.3 | Shipped dependency diagnostics and source, contract and test navigation |
| 0.4 | Shipped saved review indicators and Go symbol navigation |
| 0.5 | Shipped native workspace sidebar for review, dependencies, policy, coverage and contract browsing |
| 0.6 | Shipped guided review with a Git base, linked evidence and explicit reconciliation decisions |
| 0.7 | Shipped [local read-only MCP](mcp.md) with `trellis_context` |
| 0.8 | Shipped `trellis_search` |
| 0.9 | Shipped `trellis_impact` |
| 0.10 | Shipped `trellis_review` for Git changes, contract changes and review state |
| 0.11 | Shipped `trellis_check` and `trellis_workspace`. 0.11.1 adds `ignore` lines for fixtures and corrects linked paths in the CLI |
| 0.12 | Proposed `trellis_plan` experiment. It needs its own design first |

Keep decisions and graph rules in Go. Editor UI should distinguish saved evidence
from unsaved edits and never infer that tests passed. Git tags mark releases
of the Go module. Keep the extension out of the marketplaces for now.
Open items include completion, inline policy checks and indexing performance
for large projects.

For each increment, run Go tests and vet, both editor smoke tests, Trellis lint
and coverage. Review changed sidecars before recording decisions. Commit local
checkpoints and install the binary and VSIX together.
