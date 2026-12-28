# Adopt Trellis in an existing project

Start in an application directory that contains the sources and their tests.
Run the commands below from that directory. For multiple applications, use
a separate scope for each unless you want one graph of shared handles.

## 1. Find a manageable first scope

Inventory a directory before making a check mandatory.

```sh
trellis coverage --include 'app/**/*.rb'
trellis graph build .
trellis lint .
```

A coverage report names both missing sidecars and sidecars left after
source deletion. Graph resolution covers only declared dependencies.
A graph can resolve every handle while entire units remain undocumented.

Choose a small path you can cover completely. For example, commit this
[coverage configuration](../spec/coverage.md) as `.trellis-coverage`.

```text
include app/billing/**/*.rb
exclude app/billing/generated/**
```

Without includes, coverage counts all regular files in scope, including
tests and documentation. Exclude ordinary test files when they share a
source directory, for example with `exclude **/*_test.go`. Link them from
the source specification instead. Flags add to the configuration. Exclusions
always win. Expand the scope as you cover more files.

**Only coverage uses this configuration.** Graph, lint, diff and reconcile
each use the roots you pass them. Keep standalone example contracts outside
a strict reconciliation tree. Select a root that includes linked tests.

## 2. Establish a baseline one unit at a time

For `app/billing/payment.rb`, inspect the implementation, callers,
existing tests and the decision that established the payment rule.
Read or create `app/billing/payment.rb.trellis` using the
[format guide](../spec/format.md). Describe a failure the next agent
might overlook. Link the tests that distinguish it from success.

```trellis
@test: "../../spec/billing/payment_spec.rb"
```

Each path is relative to the sidecar. A shared test file can serve several
contracts. Editing it will flag each linked contract for review. Prefer a
focused file when possible. Omit the link if no relevant test exists.

Run the project's tests. Confirm that the test checks the stated behavior.
If the source and contract disagree, resolve the requirement first. Then
record the initial agreement and commit the sidecar with its fingerprints.

```sh
trellis reconcile app/billing/payment.rb --init --reason "Checked that a declined charge leaves the balance unchanged"
trellis reconcile --check app/billing/payment.rb
```

There is no bulk acknowledgment. During adoption the default check reports
untracked sidecars and permits them. It still fails for missing inputs,
including missing tests or sources.

## 3. Review the next change

Check for existing drift before editing. Inspect the contract diff with
`trellis diff --base HEAD` for local work. For a branch, choose the agreed
base commit, for example `trellis diff --base "$(git merge-base main HEAD)"`.
Read removed promises and both lists of direct consumers. Check earlier
consumers even when the current graph has lost the connecting handle.

| Observation | Review decision |
|---|---|
| A helper moved, contract bytes stayed the same | Rerun relevant tests and use `--unchanged-contract` with the reason the interface still holds. |
| Only a test changed | Check whether a weaker assertion hid a regression. Use `--unchanged-contract` if the promise still holds. |
| A new rule is authorized | Change the contract, implementation and tests as needed. Use `--updated-contract` after checking the rule. |
| Only formatting or a test link changed | The contract digest changed. Use `--updated-contract` and describe the mechanical change. |
| A guarantee disappeared without authorization | Preserve the prior guarantee and investigate. Leave unresolved drift visible. |

For example, after a private refactor run the following command.

```sh
trellis reconcile app/billing/payment.rb --unchanged-contract --reason "Extracted a private helper. Decline and retry tests still pass."
```

Review the diff again before committing. A matching fingerprint cannot
explain whether a removed guarantee was authorized. Refresh `@reviewed`
after deliberately revisiting the specification's continued relevance.
Reconciliation leaves that date alone.

## 4. Introduce CI checks progressively

Run the project's normal tests separately. From an application root with
a complete coverage scope, use the following shell checks.

```sh
set -eu
trellis lint .
trellis coverage --check .
trellis reconcile --check .
summary=$(trellis graph build .)
printf '%s\n' "$summary"
# Enforce this line only for a graph expected to resolve every handle.
printf '%s\n' "$summary" | grep -Eq '^unresolved:[[:space:]]+0$'
```

After every sidecar in the reconciliation tree has a baseline, replace the
reconciliation command with `trellis reconcile --check --require .`.
This also catches removal of all fingerprints from a surviving sidecar.
Coverage catches removal of the sidecar itself for eligible sources. If both
files disappear, review the deletion in the Git diff.

Make the [contract diff](../spec/diff.md) available to reviewers. Fetch
the selected base revision in shallow CI checkouts. A successful diff means
the comparison completed. It does not indicate approval.

## 5. Give agents the same instructions

Install the [agent skill](../skill/TRELLIS_SKILL.md) and relevant
[language guidance](../skill/addendums/). Update any local copies explicitly.
Record the application root, test command, coverage scope and review base
in project instructions. Ask agents to report unresolved disagreements and
the evidence they checked. See the [worked example](../examples/review/README.md)
for a complete rehearsal.
