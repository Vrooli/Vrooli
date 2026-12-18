# Workflow adoption

## Decision rule

Use this test before integrating an agent:

```text
human composes prompt + human reads reply  -> Run / conversation session
code composes input + code consumes result -> declared Workflow
no agent judgment                         -> deterministic domain action
```

This is an ownership boundary, not a complexity threshold. A one-turn,
code-owned interaction is a workflow because its contract, prompt provenance,
budget, and result validation must be reviewable before it runs.

## Local draft start boundary

The Connect workflow-start operation normally requires a verified caller under
Agent Manager's operation middleware. Git Control Tower has one narrower
fail-open fallback for staged-message drafting: `StartWorkflowExecution` with
owner `git-control-tower` and workflow key `git-control-tower/staged-message` or
`git-control-tower/staged-message-deep` can continue without a verified
principal. The check is independent of peer IP because local proxies and
container networking make it unreliable. Agent Manager removes caller-supplied
human and agent attribution before dispatch. The workflow revision still checks
the `programmatic` trigger policy, recursion bounds, budgets, and typed result;
the exception cannot start another workflow or perform repository mutations.
Workflow starts use the immutable active revision. Declaration and Prompt
Manager reconciliation belongs to Agent Manager startup or its explicit
reconciliation operation. If a GCT message workflow is absent from a fresh
catalog, its first start bootstraps that declaration once before admission;
normal starts do not rescan the catalog. This keeps prompt-service availability
and whole-catalog parsing off the recurring job-start path while retaining
fresh-install behavior.
The classifier decodes both Connect `application/proto` and `application/json`
requests; a JSON-only middleware test is insufficient because the generated Go
client uses binary protobuf on the live service call.

The initiator is derived from verified request identity or a presented agent
identity token. A caller-controlled `X-Vrooli-Workflow-Initiator` header is not
authority. Keep a regression at the HTTP middleware boundary for the exact
workflow owner/key, malformed proof, and proxied-peer cases whenever this
contract changes. Include a binary Connect request and an unverified agent-shaped
principal so transport encoding and principal classification match production.

## What a consumer keeps

A consumer scenario owns only its domain boundary:

1. Build a typed, bounded, immutable snapshot from authoritative state.
2. Authorize, correlate, validate evidence for, and apply the terminal result
   exactly once.

The workflow owns the middle: prompt resolution, Run creation, structured
result validation, retry and repair policy, looping, branching, waits, child
workflows, and execution provenance. A consumer-side prompt builder, prose
parser, failure classifier, polling loop, or review-routing state machine is
unmigrated workflow logic.

## Adoption checklist

1. Name the domain transition and decide whether it is conversational,
   programmatic, or deterministic.
2. Declare a workflow with an input schema, output schema, budgets, typed
   terminal outcomes, and bindings.
3. Put substantive reusable instructions in a Prompt Manager skill and use a
   `promptRef`; keep declaration-local framing limited to typed bindings and
   transition-specific facts.
4. Reconcile in validate-only mode. Prompt references resolve and pin during
   reconciliation, so an execution revision cannot silently change when a
   skill changes.
5. Implement only the consumer input-snapshot and exact-once apply adapters.
6. Test malformed output, abstention, cancellation, stale input, duplicate
   delivery, required evidence, and restart recovery as relevant to the
   transition.
7. Remove the old consumer-owned method seam in the same change. A wrapper
   around a surviving prompt parser or loop is not a completed migration.

## Fixed worker authority

For an implementation boundary, put the literal `sandboxConfig` on its Run node.
The workflow revision pins this configuration alongside the prompt and budgets;
worker output and prompt bindings cannot replace it. `scopePathTemplate` selects
the workspace, not its write permissions. Set `writePolicy.paths` to the existing
paths the worker may edit, or an empty array for read-only review. Set protected
mode, `networkMode: "none"`, `manualReview: true`, `autoApply: false`, and
`applyOnFailure: false` for a worker that cannot publish its own changes.

Dispatch passes the node's explicit network mode to both native runner controls
and the sandbox. Omitted fields retain ordinary profile defaults; omission is not
a restricted-worker policy. Continue nodes retain the source run's persisted
authority and offer no authority override. A new boundary requires a new reviewed
revision; it is not a worker-authored prompt change. Host path existence and alias
containment remain launch-time checks owned by Workspace Sandbox.

This pins run authority; it does not by itself authorize who may register a
workflow, prove all transports isolated, or qualify a candidate for publication.

For consumers that operate several registered checkouts, a Run node may declare
`projectRootTemplate` in addition to `scopePathTemplate`. Root placeholders must
bind only to immutable `workflow_input`, never worker output. The consumer must
resolve the selected repository through its trusted registry rather than accept
an arbitrary UI path. Agent Manager requires an absolute, clean, existing
directory and resolves symlinks before persisting the task root. Workspace
Sandbox still confines scope and writes to that root; this does not grant new
write authority. Omitted `projectRootTemplate` retains the configured default.

## Typed results

Typed nodes require a present, valid result before successful routing. A success
flag, prose handoff or completed goal cannot substitute for it. This applies to
sequential nodes and parallel joins. A valid `accepted: false` is a rejection,
not an execution error; route it explicitly through the existing typed branch.

## Prompt ownership

Author exactly one of `promptTemplate` or `promptRef` for a Run/Continue node.
Prefer `promptRef` when instructions are reusable or need Prompt Manager
governance. Agent Manager resolves the reference at reconcile time and embeds
the resolved prompt plus its provenance into the immutable workflow revision.
See [scenario declarations](../reference/scenario-declarations.md#referencing-a-prompt-manager-skill-promptref).

## Consumer example

```text
Swarm Manager: authorize work + snapshot backlog item
    -> Agent Manager: execute declared plan-repair workflow
    -> Plan Manager / Test Genie: supply authoritative validity/evidence
    -> Swarm Manager: verify correlation and apply typed terminal result once
```

The workflow never mutates the consumer's domain directly; it returns a typed
result for the consumer's explicit, authoritative apply action.
