# Trellis for VS Code and Cursor

Open a folder containing sidecars and select a handle to navigate its
declared dependencies. The extension runs a separate `trellis lsp` process.
Use a binary from the same checkout to get the latest server features.

## Develop locally

From the repository root, use the [Go and C compiler prerequisites](../../README.md#dependencies)
in the root README, Make, Node.js 22 or newer and npm. The first build
downloads locked client dependencies. Packaging also downloads a pinned
version of the VSIX packager.

| Command | Result |
|---|---|
| `make build` | Build the checkout's `./trellis` |
| `make extension-dev` | Build that binary, type-check and bundle the client |
| `make extension-test` | Verify saved review indicators, navigation and live diagnostics in an isolated VS Code profile |
| `make extension-test CODE=cursor` | Run the same checks in Cursor |
| `make extension` | Package a local VSIX under `editors/vscode/` |
| `make extension-install` | Package and install in VS Code |
| `make extension-install-cursor` | Package and install in Cursor |

Open the repository root in VS Code, choose **Trellis Extension Development
Host** in Run and Debug and press F5. The launch task builds both components.
The new window uses the checkout binary via `TRELLIS_DEV_BINARY`. Restart
the session after edits to rebuild. No extension installation is required.

For regular use, run `go install ./cmd/trellis` with your Go bin directory
on PATH, or set `trellis.executable` to an absolute path. The install targets
update only the extension. Reload existing editor windows after upgrades.
You can also use **Extensions: Install from VSIX** with the packaged file.

## Configuration

| Setting               | Default     | Purpose                                                    |
|-----------------------|-------------|------------------------------------------------------------|
| `trellis.executable`  | `"trellis"` | Path to the trellis binary. Use absolute path if needed.   |
| `trellis.trace.server`| `"off"`     | LSP trace verbosity (`off` / `messages` / `verbose`).      |

## Review one contract

1. Open a source file or sidecar and run **Trellis: Review Contract**.
   The same action appears beside contract rows in the Workspace tree.
2. The Review pane shows the saved fingerprint status. Select **Git base**
   to choose a branch, tag or commit. The comparison defaults to HEAD and
   stays pinned to the resolved commit. This is independent of the last
   fingerprint review.
3. Select **Contract**, **Source** or any **Test** to compare the working file
   with that commit. New files have an empty left pane. Without HEAD the
   entries open the files directly. The test list uses the current sidecar,
   so check its diff for removed links. Run the relevant tests separately.
4. When ready, select **Record decision…**, choose the decision, explain the
   evidence and confirm. Use **Initial review** for an untracked pair,
   **Updated contract** for changed contract bytes, or **Unchanged contract**
   for implementation or test changes alone. A choice that disagrees with
   the saved contract is refused before you write a reason. Current pairs have no write action.
5. To leave the discrepancy unresolved, cancel or select **Close review**.
   Save any edits and **Reload saved evidence** before reviewing a new snapshot.

The command updates only the sidecar's reconciliation metadata via the
Trellis CLI. It does not stage files, commit changes or run tests.
Unsaved inputs and changes since inspection block recording. The sidebar
reviews one contract at a time in the first workspace folder.

## Browse the workspace

Select the Trellis leaf in the Activity Bar. Expand a section to open a
contract or jump to a finding. Hover over a row for its full relative path.
The tree reads saved files under the first workspace folder. It refreshes
when shown, after saves, when the window regains focus and when another tool
changes files on disk. It ignores dot folders and `node_modules`. Use
**Refresh Workspace** if your editor excludes a folder from file watching.

The Contracts list, dependency count and lint findings cover the full graph.
Review required and Untracked use the project's coverage scope when present.
Without `.trellis-coverage`, the view inspects discovered contracts and
leaves coverage unconfigured. Coverage gaps include both missing contracts
and missing sources. The paired count measures file presence, not review status.

## See what changed since review

Open a project folder with sidecars, then open a source file. The Trellis
CodeLens above the first line opens the contract. The status bar switches
between source and contract. Both report the last **saved** state and flag
unsaved edits to the pair or its linked tests separately.

| State | Meaning |
|---|---|
| current | Saved fingerprints match the last review |
| untracked | No review baseline has been recorded |
| source, contract or verification changed | One or more saved inputs differ from the baseline |
| unavailable | Inspection failed. See Problems for the reason |

For open pairs, drift and inspection errors also appear as Explorer badges
and warnings on the contract in Problems. These checks use the first
workspace root. They do not run tests or record review decisions.

Try opening `examples/review/tickets.go` in this checkout. Save a comment
in the linked test file to see **verification changed**. Restore the original
test content and save again to see **current**. For an intentional change,
review all three files and use the CLI to record the decision.

## Navigate and check contracts

- Run **Trellis: Switch Between Source and Contract** from either file.
  The command opens an existing partner and never creates a missing file.
- Use **Go to Implementation** on a provided handle to open its source.
  Line anchors select their first line. A Go `symbol:` anchor jumps to a
  unique function, method, type, variable or constant in the saved file.
  Ambiguous or unsupported anchors and files with Go syntax errors open
  at the top. Follow a quoted `@test` path to open the linked test.
  These LSP targets must exist inside the workspace.
- Open a project folder to see `broken-link` and `duplicate-provides`
  diagnostics in open contracts. Unsaved buffers take precedence over
  indexed files. Standalone files still get per-file checks.
  Workspace diagnostics use the first workspace root.

- `*.trellis` files are recognized as language `trellis`.
- TextMate-based syntax highlighting (frontmatter keys, block keywords,
  scenario kinds, step keywords, RFC 2119 keywords, handles, dates,
  comments, single-quoted literals).
- `#` line comments toggle with the standard VS Code shortcut.
- The extension starts `trellis lsp` on stdio and forwards
  open/change/save events; lint diagnostics appear in the Problems panel
  and inline as red/yellow squiggles.
- Hover on a `Consumes:` handle shows the provider's feature name,
  summary, and source filename. Hover on a `Provides:` handle
  self-documents.
- `Go to Definition` (F12, Ctrl-click) on a `Consumes:` handle jumps to
  the matching `Provides:` entry in the producer sidecar.
- Find All References (Shift+F12) on a provided or consumed handle includes
  matching uses in unsaved sidecars. Try `parser.Parse` in
  `internal/parser/parser.go.trellis` in the Trellis checkout.
- External creates, changes and deletes of sidecars refresh the saved index.

## Troubleshooting

- Output panel → "Trellis Language Server" shows the server's logs.
- Set `trellis.trace.server` to `verbose` to log every JSON-RPC message
  exchanged with the server.
- `Developer: Reload Window` after changing the `trellis.executable`
  setting.
