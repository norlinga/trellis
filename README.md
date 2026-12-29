# Trellis

Trellis helps people and coding agents preserve the intended behavior of a
codebase as it changes. A `.trellis` sidecar beside a source file records
what the unit promises, which contracts it relies on and where its
responsibility ends. The same format works across languages.

An agent can change the code and its tests together and still lose a
requirement. Trellis shows which guarantees changed, identifies declared
consumers and flags files that have changed since their last review.

- [Why keep three views of a feature?](docs/philosophy.md)
- [Explore local MCP and a shared Trellis service](docs/agent-services.md) (proposal)
- [Adopt Trellis in an existing project](docs/adoption.md)
- [Run the ticket limit example](examples/review/README.md)
- [Write a sidecar](spec/format.md) or [configure architecture policies](spec/policy.md)

---

## Status

| Component | State |
|---|---|
| Format spec (`spec/format.md`, `spec/policy.md`) | v0.1 stable |
| Tree-sitter grammar ([`tree-sitter-trellis`](https://github.com/norlinga/tree-sitter-trellis), separate repo) | v0.1.0, set in `go.mod` |
| Dependency graph CLI (`trellis graph …`) | v0.1 — six graph commands |
| Linter (`trellis lint`) | v0.1 — structural, design, policy and review age checks |
| Policy packs (`*.trellis-policy`) | v0.1 — `layer_dependencies` + `stability_tiers` |
| Language server (`trellis lsp`) | v0.6 — workspace summaries, saved review status, dependency diagnostics, hover, references, definitions, implementations and test links |
| Editor integrations (`editors/`) | Neovim + VS Code/Cursor (extension v0.6) |
| MCP server (`trellis mcp`) | v0.11 experimental — [read-only tools](docs/mcp.md) to find a contract, read its context, follow its consumers, review a change and check the workspace |
| Review tools | Experimental — inline fingerprints, diff, reconcile and coverage |
| Agent skill (`skill/TRELLIS_SKILL.md`) | v0.1 — drop-in workflow gate |

The review commands and fingerprint metadata are experimental. The base
grammar accepts these fields without a separate parser upgrade.

---

## What's in this repository

- **The `trellis` CLI** — `cmd/trellis/`, with subcommands for graph
  queries, linting, contract review, coverage, and starting the LSP.
- **The format spec** — `spec/format.md` (sidecars), `spec/policy.md`
  (policy packs).
- **The agent skill** — `skill/TRELLIS_SKILL.md`. A single
  agent-agnostic markdown document containing the workflow gates an AI
  coding agent should run before creating or modifying files.
- **Editor integrations** — `editors/neovim/`, `editors/vscode/`. The
  VS Code extension also serves Cursor (Cursor consumes VS Code
  extensions natively).
- **Example policy pack** — `policies/examples/architecture.trellis-policy`.
- **Test fixtures** — `testdata/valid/` (standalone contracts without source files), used by both the test suite and as worked examples.
- **The toolchain dogfoods itself** — the `*.trellis` sidecars
  co-located with source files in `cmd/` and `internal/` are the
  canonical worked examples in a Go codebase.

The tree-sitter grammar lives in its own repository at
[`norlinga/tree-sitter-trellis`](https://github.com/norlinga/tree-sitter-trellis)
because the tree-sitter ecosystem expects grammars as standalone
targets.

---

## Quick start

### Build and install the binary

```sh
go install github.com/norlinga/trellis/cmd/trellis@latest
trellis --help
```

Go puts the binary in `$(go env GOPATH)/bin`. Add that directory to your PATH.
To work on Trellis or to run the examples below, clone the repository.

```sh
git clone https://github.com/norlinga/trellis.git
cd trellis
go build -o ./trellis ./cmd/trellis
sudo install -m 0755 ./trellis /usr/local/bin/trellis
```

### Dependencies

| Task | Requirements |
|---|---|
| Install or build the CLI | Go 1.25 or newer, and cgo with a C compiler such as gcc or clang |
| Compare with a Git revision (`trellis diff`, the MCP tool `trellis_review`, guided review) | Git |
| Build the VS Code and Cursor extension | Node.js 22 or newer, npm and Make |

Go downloads the other modules in `go.mod`. One of them is the parser from
[`tree-sitter-trellis`](https://github.com/norlinga/tree-sitter-trellis), which
defines the `.trellis` syntax. You do not need a checkout of it, unless you
[change the grammar](#companion-repository).

### Try it on the bundled fixtures

```sh
# Lint the sample sidecars (some warnings expected — they're fixtures).
trellis lint testdata/valid

# Build and inspect the dependency graph.
trellis graph build testdata/valid

# Walk one sidecar's outbound dependencies.
trellis graph deps testdata/valid/create_subscription.rb.trellis

# Find sidecars whose Provides have no consumer.
trellis graph orphans testdata/valid
```

### Review a change

Use these read-only commands from the workspace root. The examples target
this repository's implementation. The sample sidecars in `testdata/valid`
intentionally have no adjacent sources and fail reconciliation if included.

```sh
./trellis diff --base HEAD
./trellis coverage --check
./trellis reconcile --check internal
./trellis reconcile --check cmd
```

1. [Diff](spec/diff.md) shows changed terms and the previous and current
   consumers. Read removed guarantees even when the tests pass.
2. [Coverage](spec/coverage.md) finds missing specifications and missing
   sources. Commit a `.trellis-coverage` file to share the scope. Add
   `--check` to enforce complete pairing in that scope.
3. [Reconcile](spec/reconcile.md) compares source, specification and
   optional test fingerprints. Use `--require` to reject untracked sidecars
   once every unit in the selected tree has a baseline.

A **declared** contract records intent. A **reconciled** contract records
the exact files someone reviewed together. A **verified** guarantee needs
independent evidence, such as a passing test that checks that guarantee.
Trellis tracks file changes and leaves verification to your test workflow.

Add an optional `@test: "payment_test.go"` line for each relevant test file,
relative to the sidecar. Review the implementation and run the tests.
Record the first review with a reason specific to that decision.

```sh
trellis reconcile payment.go --init --reason "Checked retry limits against the timeout tests"
```

The [inline fingerprints](spec/format.md#optional-review-fingerprints)
work without Git. Only the diff command requires Git.

### Check Trellis itself

The [coverage scope](.trellis-coverage) includes the Go implementation and
the Lua and TypeScript editor clients. Unit tests attach to the contracts
they exercise. The graph models dependencies between workspace units.
Third-party APIs described in the contracts do not have local providers.

```sh
go test ./...
./trellis coverage --check
./trellis graph build cmd internal editors/neovim editors/vscode/src
./trellis lint cmd internal editors/neovim editors/vscode/src
for root in cmd internal editors/neovim editors/vscode; do
  ./trellis reconcile --check --require "$root" || exit 1
done
./examples/review/run.sh
```

The graph summary reports unresolved handles even when the command exits
successfully. Investigate any unresolved workspace dependency. The
[adoption guide](docs/adoption.md) includes a CI check for this condition.

---

## Repository layout

```
trellis/
  cmd/trellis/          # CLI entry point
  internal/
    cli/                # command registration and output
    fingerprint/        # review inputs and inline metadata
    parser/             # tree-sitter binding wrapper; everything Trellis-aware goes through this
    graph/              # Provides:/Consumes: graph builder + queries
    lint/               # rule definitions, workspace loader, policy pack consumer
    evidence/           # shared read-only queries for the editor and agents
    mcp/                # Model Context Protocol adapter
    lsp/                # Language Server (diagnostics, hover, definition)
  docs/                 # philosophy and adoption guide
  examples/review/      # executable review walkthrough
  spec/
    format.md           # the sidecar format reference
    policy.md           # the policy pack format reference
  skill/
    TRELLIS_SKILL.md    # workflow gates for AI coding agents
  policies/
    examples/           # reference policy packs (skipped by lint discovery)
  editors/
    README.md           # install overview
    neovim/             # filetype + nvim-lspconfig client
    vscode/             # VS Code / Cursor extension (LSP client + TextMate grammar)
  testdata/valid/       # standalone parser and graph fixtures
  trellis               # built binary (gitignored)
```

Plus `*.trellis` sidecars co-located with source files throughout
`cmd/` and `internal/` — the toolchain's own use of the format.

---

## CLI surface

| Command | What it does |
|---|---|
| `trellis graph build <paths>` | Discover, parse, summarize the workspace dependency graph |
| `trellis graph deps <file.trellis>` | What this sidecar's `Consumes:` resolves to |
| `trellis graph dependents <file.trellis>` | Sidecars that consume something this one provides |
| `trellis graph downstream <file.trellis>` | Transitive `dependents` — blast radius |
| `trellis graph orphans <paths>` | Sidecars whose `Provides:` have no consumer |
| `trellis graph parse <file.trellis>` | Print the parsed S-expression tree |
| `trellis locate <handle> [paths] --json` | Find providers and their source anchors |
| [`trellis diff [directory] --base HEAD`](spec/diff.md) | Compare the working tree with a Git revision and show direct consumers |
| [`trellis reconcile [path] --check`](spec/reconcile.md) | Check reviewed files. Use a decision flag and reason to record one review |
| [`trellis coverage [directory] --check`](spec/coverage.md) | Check source and sidecar pairs within a configured scope |
| `trellis lint <paths>` | Check format, graph and design rules. Errors fail the command |
| `trellis lsp` | Run the Language Server over stdio (consumed by editors) |
| [`trellis mcp --root <directory>`](docs/mcp.md) | Serve read-only contract evidence to agents over stdio |

All subcommands accept `--help`. Graph queries about one unit take a
**sidecar path** such as `foo.rb.trellis`. Reconciliation also accepts the
paired source path. Lint checks review age. Use reconciliation to check
fingerprints.

---

## Authoring sidecars

Read `spec/format.md` first. It is the authoring guide — file-pairing
conventions, the Consumes Discipline (the most error-prone part), the
override mechanism, common anti-patterns.

For worked examples, look at:

- `testdata/valid/*.trellis` — three Rails-flavored sidecars that
  exercise prefixed handles (`Event:`), descriptions, and scenarios.
- The `*.trellis` sidecars co-located with source in `cmd/` and
  `internal/` — Go-flavored, dogfooded against the toolchain itself.
- `tree-sitter-trellis/examples/` — the canonical reference example.

The **normative grammar** is `tree-sitter-trellis/grammar.js`. When
prose docs and the grammar disagree, the grammar wins.

---

## Editor integration

See `editors/README.md` for the install path. Both editors get the same
LSP capabilities the server advertises today: diagnostics-as-you-type,
hover (consumer-handle → provider's feature info), jump-to-definition
(consumer-handle → provider sidecar), Find References, implementation navigation and linked tests.

- **Neovim** — drop `editors/neovim/trellis.lua` into your runtime and
  call `require("trellis").setup()`.
- **VS Code / Cursor** — use the [local development guide](editors/vscode/README.md)
  for F5 development, testing and VSIX installation. The extension contributes language registration, a
  TextMate grammar, source CodeLens, status bar and Explorer warnings
  for saved review drift in open pairs. Open the Trellis Activity Bar view
  to browse workspace findings and coverage. Use **Trellis: Review Contract**
  for Git comparisons and an explicit review decision. See the [IDE roadmap](docs/ide-roadmap.md).

The LSP server scans the workspace folder at startup to build the
cross-file index; cross-sidecar resolution (hover and F12) only works
when you open a folder, not a single file.

---

## Agent skill

Install the [agent skill](skill/TRELLIS_SKILL.md) where your agent reads
project instructions. Include the relevant [language addendums](skill/addendums/).
The skill covers handle naming, dependency selection, checks before editing,
contract review and reconciliation. Refresh project-local copies when you
upgrade the CLI. Keep local test commands and coverage boundaries in your
project instructions.

---

## Policy packs

`*.trellis-policy` files declare cross-sidecar architectural rules
enforced by the linter. v1 supports two rule kinds:

- **`layer_dependencies:`** over `@layer:` frontmatter — `domain MUST
  NOT consume infrastructure`, etc.
- **`stability_tiers:`** over `@stability:` frontmatter — `stable MUST
  NOT consume experimental`.

`MUST NOT` is enforced at error severity; `MAY` is parsed but currently
informational (substrate for a future default-deny mode).

Format reference: `spec/policy.md`. Worked example:
`policies/examples/architecture.trellis-policy`. Discovery walks lint
roots and skips `examples/` directories so reference packs don't
accidentally enforce.

---

## Companion repository

The tree-sitter grammar — the parser the rest of the toolchain depends
on — lives at
[`norlinga/tree-sitter-trellis`](https://github.com/norlinga/tree-sitter-trellis).
Its README documents the syntax, the corpus tests and the versions that the Go
bindings need. Trellis depends on a tagged version of the grammar. The grammar
does not depend on Trellis.

To test a grammar change before its release, clone both repositories side by
side and create a Go workspace in this one. Git ignores the workspace file.

```sh
go work init . ../tree-sitter-trellis
go test ./...
rm go.work   # use the version in go.mod again
```

### Release a version

1. If the grammar changed, [release it first](https://github.com/norlinga/tree-sitter-trellis#release-a-version).
   Then run `go get github.com/norlinga/tree-sitter-trellis@<version>` and
   `go mod tidy` here. Use the same `go-tree-sitter` version in both.
2. Set the version in `internal/mcp/server.go` and run the
   [repository checks](#check-trellis-itself) without a `go.work` file.
3. Commit, push, then tag the commit with that version, such as `v0.11.1`, and
   push the tag. Do not add a `replace` line to `go.mod`, because `go install`
   refuses it. Never move a published tag.

The extension and the sidecar format have their own version numbers.

---

## Contributing

Run the [repository checks](#check-trellis-itself) before opening a PR.
Review `trellis diff --base main` against the appropriate base. Reconcile
each affected sidecar with a reason after checking the implementation and
its tests. A shared test change can affect more than one sidecar.

Beyond that:

- New diagnostic codes are a public API. Once shipped, downstream
  tooling (editors, CI scripts, policy files) keys off them — naming
  changes need explicit migration notes.
- New format constructs require a corresponding tree-sitter grammar
  change in the companion repo plus a corpus test demonstrating it.
- New lint rules should land with a fixture in `testdata/` and at
  least one test case demonstrating both the firing path and a
  non-firing path.

---

## License

MIT. See `LICENSE`.
