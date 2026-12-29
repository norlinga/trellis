# Local IDE roadmap

Use this file to resume work alongside the [editor guide](../editors/vscode/README.md)
and the [longer-term product exploration](agent-services.md). Versions describe
local tooling. The sidecar format has its own version.
See the [0.6 completion and MCP handoff](0.6-handoff.md) before starting 0.7.

| Stage | Scope |
|---|---|
| 0.2 | Shipped local packaging, F5 development, references and file watching |
| 0.3 | Shipped dependency diagnostics and source, contract and test navigation |
| 0.4 | Shipped saved review indicators and Go symbol navigation |
| 0.5 | Shipped native workspace sidebar for review, dependencies, policy, coverage and contract browsing |
| 0.6 | Shipped guided review with a Git base, linked evidence and explicit reconciliation decisions |
| 0.7 | In progress. [Local read-only MCP](mcp.md) with `trellis_context`. Impact and review tools remain proposed |

Keep decisions and graph rules in Go. Editor UI should distinguish saved evidence
from unsaved edits and never infer that tests passed. Keep distribution local.
Open items include completion, inline policy checks and indexing performance
for large projects.

For each increment, run Go tests and vet, both editor smoke tests, Trellis lint
and coverage. Review changed sidecars before recording decisions. Commit local
checkpoints and install the binary and VSIX together.
