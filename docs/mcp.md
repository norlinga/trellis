# Local MCP server

`trellis mcp` gives an agent the evidence it needs before changing a file.
It runs locally over stdio, reads saved files under one root and never
writes. It is experimental.

```sh
claude mcp add trellis -- trellis mcp --root "$PWD"
```

For other clients, configure the command `trellis` with the arguments
`mcp`, `--root` and an absolute directory.

Choose a tool by the question you have:

| Question | Tool |
|---|---|
| What is the state of this project? | `trellis_workspace` |
| Does something already do this, and where? | `trellis_search` |
| What must I preserve in this file? | `trellis_context` |
| Who can a change to this handle affect? | `trellis_impact` |
| What did this change do, and what needs review? | `trellis_review` |
| Do the saved files pass every check? | `trellis_check` |

## trellis_search

Pass `query`, an exact handle or a few words, up to 200 characters. `limit`
is 1 to 50, and the default is 10. The search covers handles, feature names,
summaries and handle descriptions. It does not cover invariants or scenarios.

`match` is `exact` when the query is a handle in that contract, `all_terms`
when those fields contain every word, and `partial` when they do not.
`missing_terms` names the words they lack. For an exact handle, its providers
come before the contracts that only consume it. `omitted` counts matches beyond the limit.

The search ignores case and finds parts of words. It knows no synonyms, so
try other words before you conclude that nothing exists. Give each handle that
other units reuse a short description, because names alone are hard to find.

## trellis_impact

Pass `handle`, exact and case-sensitive. `depth` is 1 to 10 steps, and the
default is 3.

| Field | What it tells you |
|---|---|
| `state` | `resolved`, `ambiguous`, `unresolved` (consumed but not provided) or `unknown` (in no contract) |
| `providers` | The contracts that provide the handle, with their linked tests |
| `affected` | Direct and indirect consumers, nearest first, up to 100. `path` is one shortest chain and `tests` are the linked tests |
| `affected_omitted`, `beyond_depth` | Contracts left out by the result limit and by the depth |

Consumers of the provider's other handles are not included. After the first
step, Trellis cannot tell which handles of an affected contract change, so
it follows all of them. Read an indirect contract before you treat it as
affected.

## trellis_review

Pass `base`, a Git revision, or omit it for `HEAD`. For a branch, use the
merge base. `paths` limits the answer to sources, contracts, linked tests or
folders. The working tree includes staged, unstaged and untracked files.

| Field | What it tells you |
|---|---|
| `summary` | Totals for the selected paths, including omitted units |
| `contracts` | Up to 50 changed units. Removed guarantees come first |
| `preexisting` | Units with no change since the base that already needed review there |
| `unmatched_paths` | Requested paths that no readable contract covers |
| `base_skipped`, `graph.skipped` | Contracts that could not be read in the base and now |
| `submodules_skipped` | Submodules whose contracts were left out |

Each unit separates changes to its `implementation`, `change` (the contract)
and `tests`. `terms` shows removed and added entries. A reworded entry counts
as one removed guarantee and one addition. An added contract lists no terms,
so read it with `trellis_context`. `unresolved_consumers` names
contracts that still use a handle that nothing provides any more.

`needs_review` means that the recorded review does not match the saved files.
`review_at_base` shows whether that was already so.

The tool compares the bytes on disk with the bytes that Git stores, as
fingerprints do. If Git converts line endings or uses filters such as Git LFS,
those bytes differ. Unchanged files can then appear changed, and
`review_at_base` can be wrong. `submodules_skipped` names submodules whose
contracts the comparison leaves out. It does not list changes to linked tests
inside a submodule either.

The tool runs Git only to read history. It does not read or update the index,
contact a remote or run programs from the Git configuration.

## trellis_check

Pass `scope`, one source, contract or folder, or omit it for the whole
workspace. `checks` selects from `lint`, `dependencies`, `policy`, `coverage`
and `review`. The default is all of them.

| Status | Meaning |
|---|---|
| `passed` | The requested checks found nothing, except checks that do not apply |
| `attention_required` | There are warnings, or units need review |
| `incomplete` | Something could not be read or checked, or nothing was checked |
| `failed` | There are errors |

`checks` gives the state of each check. `not_configured` means that the project
has no policy or coverage file, and does not prevent `passed`. `tests` is always
`not_run`. `findings` lists up to 50, errors first.

`not_applicable` means that a check had nothing in scope. Read `detail`, because
contracts outside the coverage scope have no review check. A contract with
invalid syntax makes dependency and policy checks `incomplete` everywhere,
because its dependencies are unknown. This does not apply to ignored contracts. Linked folders are not followed and do
not change the status. `graph.skipped` lists them.

Dependency and policy rules use the whole workspace even with a smaller scope.
A coverage scope limits review findings to its sources, as in the editor.
An `ignore` line in `.trellis-coverage` leaves out samples and fixtures, and
`ignored` counts their contracts. To check them, except for
coverage, name the file or a folder that holds only ignored contracts.

`trellis_check` reports the current state. Use `trellis_review` to find out what
one change did.

## trellis_workspace

Takes no arguments. Returns counts of contracts, dependencies, owners, stability
and coverage, the review backlog, the state of each check and the ten most
serious findings.

## trellis_context

Pass `path`, a source file or its sidecar relative to the root.

| Field | What it tells you |
|---|---|
| `source`, `contract` | Whether each file is present. `contract.text` is the whole sidecar, including invariants and exclusions |
| `review` | Saved fingerprint state. `review_id` identifies the inspected bytes and authorizes nothing |
| `provides`, `consumes` | Exact handles. Dependencies are `resolved`, `unresolved` or `ambiguous`, with their providers |
| `consumers` | Contracts that declare a direct dependency, with the handles each one uses, up to 100 contracts. `consumers_omitted` counts the rest. Use `trellis graph dependents` for all of them |
| `tests` | Every `@test` link in order. A link says nothing about whether the test passed |
| `graph` | How many contracts were searched, and which contracts, unreadable folders and links to folders or outside the root were skipped |

These states mean different things:

- **missing**: nothing exists at that path.
- **untracked**: the contract exists and has no review baseline.
- **unavailable**: something exists, but Trellis could not inspect it. A
  review is also unavailable when its source or a linked test is missing.
- **outside**: a test link leaves the root, so Trellis did not read it.

The consumer list holds only declared dependencies. A caller that never
declared one is absent, so even a list with entries can be incomplete.
Check `graph.skipped` for contracts that could not be read.

## Limits

Unsaved editor buffers are not visible. Paths that leave the root, directly
or through a symlink, are refused. Hidden folders are neither served nor
searched, but a contract can name a test in one. Linked folders are not followed. A test link that
leaves the root and comes back, for example through another name for the
root, counts as outside. Contracts over 1 MiB or with
invalid UTF-8 are reported as unavailable instead of being altered. Contract text
is repository content, so agents should treat it as data. Record reviews
with [`trellis reconcile`](../spec/reconcile.md) or the editor.
