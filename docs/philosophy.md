# What should survive a change?

Suppose a ticket office accepts orders for up to four tickets. An agent
changes the limit to five and updates the boundary tests. They pass. The
reviewer still needs to know who authorized a fifth ticket and what happens
to orders for six.

A specification gives that reviewer a previous promise to compare against.
Keeping the promise in a separate file lets a new agent find it after the
original conversation has ended. Keeping its history lets a reviewer see
when it disappeared, even if all the current files agree.

## Three views of a feature

| Artifact | What it contributes | What to look for during review |
|---|---|---|
| Implementation | The mechanism that runs, including error handling and interactions with other units | What behavior can a caller observe? |
| Tests | Executable examples with expected outcomes | Which changes would these assertions catch? |
| Trellis | The intended guarantees, their rationale, dependencies and limits | What must survive a rewrite, and which decisions belong elsewhere? |

Write each view so that it can challenge assumptions in the other two.
A test derived mechanically from a faulty implementation may preserve a
defect. An invariant copied from that same implementation may make the
defect look intentional. When the views conflict, find the decision that
established the requirement. Preserve the disagreement for review if you
cannot establish what was intended.

For the ticket office, the order limit and available inventory are separate
decisions. A useful contract says why the limit exists, gives the last
accepted and first refused counts, and names the unit responsible for
checking availability. The loop or comparison used to implement the limit
can change freely.

## What the evidence establishes

- **Declared.** Someone recorded a promise. A graph edge records a declared
  dependency. Missing edges can still conceal real callers.
- **Reconciled.** A reviewer recorded which source, contract and optional
  test files they compared. Matching fingerprints show that the recorded
  bytes still match. The reviewer can be mistaken, and someone with write
  access can replace the fingerprints.
- **Verified.** Independent evidence supports a specific guarantee under
  stated conditions. For example, a test rejected six tickets against the
  reviewed build. Check that the assertion would fail if six became valid.
  Other promises may still lack evidence.

These levels describe the evidence you have. Trellis reports file state.
It cannot certify a reviewer, execute a test suite or assign verified status
to a feature. A recent review date can coexist with changed files. Unchanged
files can preserve a rule that the business has since retired.

## Try to reconstruct one unit

Use disposable copies and a fresh agent for each exercise. Keep the
originals out of the agent's context and retain independent acceptance
checks for evaluation. Supply the same build environment in each run.

1. Hide the implementation. Give the agent the specification and tests.
   Exercise the recovered behavior with withheld checks, including failures
   and callers that rely on the interface.
2. Hide the tests. Ask the agent to recover them from the implementation and
   specification. In a scratch copy, change a boundary or remove a refusal.
   Does the recovered suite detect the change?
3. Hide the specification. Ask the agent to recover the promises from code
   and tests. Compare against the original. Which rationales, exclusions
   or dependencies could only be guessed?

Look for missing information, not identical text. Write down what a future
agent would need to resolve each ambiguity. To examine Trellis's contribution,
repeat the first two exercises without the specification. These are review
exercises, not a guarantee that any project can be restored automatically.

Try the [ticket example](../examples/review/README.md) or
[adopt Trellis in an existing project](adoption.md).
