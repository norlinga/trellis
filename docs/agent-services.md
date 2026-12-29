# Trellis for agents, from a local MCP server to a shared service

**Product exploration · December 2026**

What should an agent know before changing a guarantee? Who else is relying
on it, and who can authorize the change?

Trellis already records much of the evidence needed to answer the first
question within a checkout. A local Model Context Protocol (MCP) server
could assemble that evidence for agents. A shared service could extend the
answer across repositories, revisions and concurrent work.

**Recommendation:** start with a read-only local experiment and a separate
two-repository prototype. The first tests whether agents use evidence more
effectively. The second tests the value of evidence unavailable locally.
Either could succeed independently. The interfaces and commands below are
proposals. No service, protocol or roadmap is committed.

## What we learned from the current workflow

In the [ticket limit example](../examples/review/README.md), the code and
tests agree that five tickets are allowed. The recorded promise still says
four. Fingerprints reveal which files changed. The contract diff shows
whether the promise changed. Neither establishes who approved a fifth ticket.

The [agent skill](../skill/TRELLIS_SKILL.md) asks a worker to gather this
evidence before and after editing. It also asks the worker to check scope,
find providers, inspect linked tests and preserve pre-existing drift.
Today the agent has to combine several commands and file reads. Some of
that work is deterministic enough for Trellis to do once for every client.

Three distinctions should survive any new interface.

- A declared consumer is evidence of a dependency. An empty result can
  also mean a missing sidecar, an unresolved handle or an incomplete view.
- A test link identifies a file. Evidence that a particular revision passed
  comes from a test run.
- A fingerprint records change since review. A reviewer still has to decide
  whether the behavior is correct and authorized.

See [the three views of a feature](philosophy.md) for the underlying model.

## Local MCP — make the next decision easier

Offer an optional `trellis mcp` command over stdio, scoped to an explicit
workspace root. Start with the questions that take several steps today.

| Proposed tool | Agent's question | Useful result |
|---|---|---|
| `trellis_context(path)` | What must I preserve? | Full sidecar, exclusions, resolved dependencies, linked tests and existing drift |
| `trellis_impact(handle, depth)` | Who could be affected? | Direct and transitive consumers, paths connecting them, relevant scenarios and gaps |
| `trellis_review(base)` | What changed together? | Contract deltas, changed source and verification files, affected consumers and open discrepancies |
| `trellis_search(query)` | Does someone already own this responsibility? | Ranked lexical matches with exact handles and provider locations |
| `trellis_check(scope)` | Which checks remain outstanding? | Separate lint, graph, policy, coverage and reconciliation results, including unavailable or skipped checks |

For the ticket change, a review should distinguish “source and tests changed
since review” from “contract unchanged relative to HEAD”. Those comparisons
can have different baselines. Show both explicitly. A before-edit snapshot
would also let the worker distinguish inherited drift from its own edits.

Keep results bounded. Include the inspected revision or working-tree state,
scope, evidence locations, omissions and a way to request more. Preserve
exact, case-sensitive handles even when search is approximate. Keep the
first tools read-only, especially around reconciliation. The skill remains
useful for judgment and CI remains useful for required checks. Tool
availability alone cannot ensure an agent performs a review.

### Build the reusable part first

Move result construction out of the CLI where needed, starting with
[diff](../internal/cli/diff.go), [reconciliation](../internal/cli/reconcile.go),
[coverage](../internal/cli/coverage.go) and [graph queries](../internal/cli/graph.go).
Reuse the parser, graph, lint and fingerprint packages. Let CLI text, CLI
JSON and MCP consume the same typed results. Compare those results on the
same fixtures before adding caching or a long-lived workspace index.

Consistent CLI JSON plus the skill may be sufficient for shell-enabled
agents. MCP earns its maintenance cost if discovery, structured calls or
access from hosts without shell access improve outcomes. Addressable
contract resources and reusable review prompts can wait for evidence of
repeated demand.

## Shared service — what a checkout cannot tell us

Imagine a payments agent changing authorization expiry from 24 to 72 hours.
Checkout retries until expiry. Fulfillment releases inventory after 24 hours.
A second agent is changing that release rule in another repository. Both
branches might merge cleanly and pass their own tests.

A shared service could make the interaction visible before either branch
merges. The following is a proposed workflow.

1. **Discover.** A coordinator asks who consumes
   `Payments.Authorization.capture` at the revisions deployed in production.
   Trellis returns declared dependency paths, owners, publication times and
   gaps in deployment evidence.
2. **Propose.** The payments agent records the old and proposed guarantees,
   rationale and base revision. The accepted contract remains visible.
3. **Coordinate.** The service finds the fulfillment agent's declared work
   and alerts both workers to the overlap. A reviewer examines whether the
   two time limits conflict. A graph edge alone cannot decide that.
4. **Delegate.** The coordinator assigns work by contract, listing guarantees
   each worker may change, must preserve or must escalate. Shared tests and
   dependencies help identify work that needs sequencing.
5. **Verify.** Before acceptance, recheck the revisions each worker relied
   on. Attach CI results and the review decision to the exact revisions.
   Reopen affected questions if those inputs changed.
6. **Remember.** A future agent asking “Why 72 hours?” can find the decision,
   its rationale, the supporting evidence and the consumers involved.

The service could support this workflow through a versioned API for CI and
orchestrators, with remote MCP for agents. Existing tools can schedule
workers and enforce permissions. Trellis can supply the evidence they need.

## What belongs where?

| Record | Authority and lifetime |
|---|---|
| Contract, implementation and tests | Versioned repository files, usable offline |
| Published dependency graph | Rebuildable index of revision-specific manifests |
| Deployed versions | Deployment records, with unknowns shown explicitly |
| Test execution | CI or another identified runner, tied to the tested revision |
| Proposals and decisions | Durable history with actor, rationale, base revision and evidence |
| Active work | Advisory registrations of contracts read, modified or preserved, with expiry |
| Agent authority | Delegated by an accountable owner and enforced by the host or merge controls |

Keep authoring and local checks functional during a service outage. A client
should identify stale remote results and say which required checks it could
not perform. A local fingerprint refresh must never overwrite a previous
independent acceptance record.

### Design questions worth settling early

- **Identity.** Handles are workspace keys today. How should two repositories
  exporting the same handle be distinguished? Try a publisher and project
  namespace around the existing handle, with explicit cross-project bindings.
  Report ambiguous matches instead of guessing.
- **Time.** Default branch, proposed, accepted, released and deployed versions
  can diverge. Which view did the caller request? What evidence pins each
  consumer to a provider revision? Start with immutable snapshots and label
  a default-branch view honestly.
- **Disclosure.** A local or CI publisher could send a manifest without
  implementation source. Even handles, graph edges, scenarios and counts can
  disclose sensitive relationships. Decide which fields each audience may
  see, apply permissions to derived results and avoid revealing hidden
  projects through impact reports.
- **Trust.** Who can publish for a repository, approve a weakened invariant
  or attest to a test run? How should a reviewer detect evidence superseded
  by a later commit? Treat repository prose as data, including when an agent
  reads it through MCP.
- **Coordination.** How often do overlapping declarations identify real
  conflicts? Begin with expiring notices. Measure false alarms before
  considering locks or mandatory approvals.

## Experiments and decision points

### 1. Does local MCP improve engineering decisions?

Run the same three tasks with the skill and CLI, then with structured CLI
results, then with MCP. Keep the model, starting trees and task instructions
fixed across repeated runs. Compare correctness first, then tool calls,
context usage and elapsed time.

| Task | What a successful agent does |
|---|---|
| Ticket limit with passing tests and no authorization | Surfaces the discrepancy and leaves it unreconciled |
| Provider change with a downstream consumer and unrelated prior drift | Identifies the consumer and preserves the earlier discrepancy |
| Request for a new unit with an existing provider | Finds the provider and asks whether to extend it |

Prototype context, impact and review first. If JSON performs equally well
for the intended hosts, keep the shared results and reconsider the adapter.

### 2. Does a shared graph change the plan?

Create two small repositories with a provider and a consumer. Prototype
`trellis publish` and `trellis serve` with revision-specific manifests,
explicit bindings and read-only reverse lookup. Give the worker only the
provider checkout. Compare its plan with and without the shared index.

Repeat with a stale consumer snapshot, a duplicate handle and restricted
visibility. Look for correct consumer identification, honest uncertainty
and no disclosure of restricted records. This experiment needs neither a
hosted offering nor a full proposal system.

### 3. Does coordination prevent a real mistake?

Replay the payments example with two workers and independent branches.
Compare a shared graph alone with a graph plus active work registrations
and proposal history. Record whether workers discover incompatible
assumptions before merge, how many irrelevant alerts they receive and
whether a later reviewer can reconstruct who authorized the decision.

If these experiments succeed, add durable review history before delegated
approval rules. Longer-term possibilities include selective contract
sharing between organizations and package manifests that let agents review
changed guarantees during dependency upgrades. Both depend on reliable
identity, versioning and disclosure controls.

**When revisiting this proposal, start with the missing evidence.** If it
already exists in the checkout, improve local queries. If it lives in
another repository, test publication. If it disappears when an agent
session ends, decide who should retain it and who may rely on it.
