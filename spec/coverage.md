# Specification coverage

Use `trellis coverage [directory]` to find sources without contracts and
contracts whose source files disappeared. The default directory is the
current one. The command reads files from disk, including untracked files.

## Choose the sources

For a one-time report, pass quoted globs relative to the directory.

```sh
trellis coverage api --include 'app/**/*.rb' --exclude 'app/generated/**'
```

For a shared rule, put a file named `.trellis-coverage` directly in that
directory. For example, `api/.trellis-coverage` can contain these lines.

```text
# Require a contract for each application and library source.
include app/**/*.rb
include lib/**/*.rb
exclude app/generated/**
```

- Use one directive per line, with a space before the glob. Empty lines
  and lines that start with `#` are ignored.
- Write paths with `/`. A single `*` matches within a path component.
  A complete `**` component matches zero or more directories.
  Thus `app/**/*.rb` covers both `app/a.rb` and `app/models/a.rb`.
- Flags can repeat. Their globs combine with the globs in the file.
  A source must match at least one include if any exist. Exclusions win.
  Both halves of a pair use the source name, even after a source deletion.
- With no includes, every regular file is eligible, including documentation,
  tests and build outputs. Discovery skips hidden directories, symlinks,
  the root coverage file and `.trellis-policy` files. Use explicit includes
  to keep the scope consistent across environments.

### Leave out samples and fixtures

Add an `ignore` line for contracts that are not part of the project, such as
test fixtures.

```text
ignore testdata/**
```

Coverage leaves these files out, even if an include matches them. The MCP tools
`trellis_check` and `trellis_workspace` also leave their findings out of answers
about the whole project, and count them as `ignored`. The contracts stay in the
dependency graph. `trellis lint` and the editor still report on them. To check
them with `trellis_check`, name the file, or a folder that
holds only ignored contracts, as the scope. An unreadable folder or contract still makes the result `incomplete`. Versions
before 0.11.1 do not know this line and report an invalid file.

Choose a directory that also contains the tests referenced by sidecars.
The tests can be outside the include globs.

## Read the report

The command lists missing pairs and changed fingerprints in path order.
The `paired` total counts source files with adjacent sidecars. Each pair
contributes to one of `current`, `untracked` (no stored fingerprints),
`drift` or `inspection failures`. The test reference count reports how many
successfully inspected pairs have at least one `@test` link. Coverage
does not execute tests or establish that an invariant holds.

## Run in CI

```sh
trellis coverage api --check
```

A normal report permits gaps. Add `--check` to fail on an empty source
scope, a missing sidecar or a missing source. Both modes fail on invalid
configuration, traversal errors or inspection failures such as a malformed
sidecar or a missing linked test. Fingerprint drift and untracked pairs
remain visible even when coverage passes. Use `trellis reconcile --check`
to enforce reconciliation separately.
