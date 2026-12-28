# Reconcile a specification

Run from the workspace root. Compare the specification with the source and
tests before recording a decision. If they disagree, determine which behavior
is intended before you change any of them. Run the relevant tests separately.

```sh
trellis reconcile --check .
trellis reconcile app/payment.rb --init --reason "Reviewed charge and refund guarantees"
trellis reconcile app/payment.rb --unchanged-contract --reason "Extracted a private helper"
trellis reconcile app/payment.rb --updated-contract --reason "Require idempotent refunds"
```

These are alternatives at different points in the life of one contract.
Supply the source or its sidecar. The command writes one sidecar per
decision. Use a single line without double quotes for the reason.
The latest decision replaces the previous note. Git retains earlier notes.

- Without a decision the command only checks files. A directory check uses
  the selected directory as the boundary for test links. A single file uses
  the current directory or, for a file outside it, the sidecar directory.
- Untracked means the sidecar has no recorded hashes. During adoption,
  `--check` reports untracked files without failing. Use `--require` to
  reject them too, including removal of all hashes.
- Drift, missing inputs, malformed fingerprints, invalid syntax and empty
  directories fail checks. Use coverage to find missing sidecars.
- Use `--init` once. Subsequent changes require a decision consistent with
  the stored contract digest. A formatting change or an added test link
  changes this digest too. Explain such changes in the reason.
- Matching bytes do not prove correctness. Preserve independent evidence
  through tests and review any removed guarantees in the contract diff.

See [the fingerprint format](format.md#optional-review-fingerprints).
