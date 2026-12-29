# Trellis for VS Code and Cursor

Open a folder containing sidecars and select a handle to navigate its
declared dependencies. The extension runs a separate `trellis lsp` process.
Use a binary from the same checkout to get the latest server features.

## Develop locally

From the repository root, use the Go and sibling grammar prerequisites
in the root README, Make, Node.js 22 or newer and npm. The first build
downloads locked client dependencies. Packaging also downloads a pinned
version of the VSIX packager.

| Command | Result |
|---|---|
| `make build` | Build the checkout's `./trellis` |
| `make extension-dev` | Build that binary, type-check and bundle the client |
| `make extension-test` | Verify navigation and live diagnostics in an isolated VS Code profile |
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

## Navigate and check contracts

- Run **Trellis: Switch Between Source and Contract** from either file.
  The command opens an existing partner and never creates a missing file.
- Use **Go to Implementation** on a provided handle to open its source.
  Line anchors select their first line. Labels and symbols open the file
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
