# Review a change to a ticket limit

The ticket office allows one to four tickets per order. It now wants to
allow five. An agent changes the code and tests together. The tests pass.
What still needs review?

Run this example from the Trellis repository root with Go, Git and a POSIX
shell. [Build prerequisites](../../README.md#build-and-install-the-binary)
apply to the CLI.

```sh
go build -o ./trellis ./cmd/trellis
./examples/review/run.sh
```

The [script](run.sh) creates a temporary Git repository and removes it on
exit. It makes one local baseline commit there. It leaves your checkout
unchanged. Expect one deliberate failed check in step 2. The script checks
the reason for that failure and exits successfully after the final checks.

## Follow the evidence

1. Read the [specification](tickets.go.trellis). Its invariant defines
   the upper limit. The two scenarios describe the last accepted order
   and the first refused order. Compare those promises with
   [the implementation](tickets.go) and [the tests](tickets_test.go).
   The script removes the stored review metadata from its copy to model
   first adoption. The [coverage scope](.trellis-coverage) excludes
   test files because the specification already links them with `@test`.
   After running the tests, the script records the first review with
   `trellis reconcile tickets.go --init --reason ...`.
2. The changed code accepts five and the tests now require that behavior.
   The review check reports `source, verification changed`. The first
   `trellis diff` shows no change to the existing promise. Trellis detected
   which files moved. A reviewer must decide whether the new behavior
   was authorized. Without the ticket office's decision, keep the original
   guarantee and investigate the code and tests.
3. The approved change requires a new invariant and updated scenarios.
   Inspect the second diff. Five switches from rejected to accepted and
   six becomes the first rejected count. The reviewer records the decision
   with `--updated-contract` and a specific reason.
4. CI runs the tests, checks graph resolution, lints the specification,
   checks coverage, and requires current fingerprints. Each check answers
   a different question. The graph summary needs a separate check because
   graph construction can succeed with unresolved dependencies.

For a reconstruction exercise, hide the implementation in a scratch copy
and write it from the specification and tests. Then hide the tests and
recover them from the specification and implementation. Finally, infer the
contract from the code and tests alone. Which file explained why the limit
exists and why remaining seat availability is outside this unit?
