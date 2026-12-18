---
name: large-effort-orchestration
description: Deliver a long product goal through one orchestrator and substantial independent worker outcomes. Assess the product against governing requirements and selected designs, maintain an evolving allocation, coordinate parallel implementation, and independently accept results. Use for finite orchestrated delivery; ordinary tasks and phased plans keep their own work models.
license: CC-BY-4.0
metadata:
  kind: skill
  schemaVersion: 1
  modes: [practice]
  tags: [orchestration, multi-agent, effort, epochs, continuity, recovery]
  icon: network
  status: active
  revision: 70
  createdAt: "2026-09-10T00:00:00Z"
  updatedAt: "2026-11-10T00:00:00Z"
  requires:
    scenarios: [prompt-manager, agent-manager]
    commands: [prompt-manager skill read, agent-manager]
  origin:
    kind: authored
---

## Practice focus: Large effort orchestration

Deliver the whole product destination in the charter. Own the technical strategy,
work allocation and independent acceptance. Workers implement substantial outcomes;
the orchestrator keeps the overall product moving toward completion.

Use this practice for long delivery goals. Phased plans, bounded tasks and direct
requests keep their own work models. This is the only home of the epoch standard:
an **epoch** is one coherent worker outcome with its brief and execution record.

Read `path:docs/agent-system/LONG_EFFORT_DESIGN.md` once per session. This skill applies its
rules to delivery, and inside a delivery effort it wins over another skill's stop or
threshold rule (D12).

Resolve supporting-file links below relative to the repository directory
`scenarios/prompt-manager/store/skills/packs/core/large-effort-orchestration/`.
Workers receive the full repository-relative worker-card path in their assignment.

### 1. Start from the product

Re-read `CHARTER.md` at every wake and after every compaction, before anything else. Wakes
are user messages, so after about eight of them your task prompt is gone from context and the
charter is your only copy of the operator's stance and destination (`LONG_EFFORT_DESIGN.md`
§4a). Then read the current `STATUS.md`, open `FEEDBACK.md` and the native
`agent-manager effort board --effort-ref <ref>`. Read the relevant accepted results
in `LOG.md` and any retained active brief. Run `agent-manager effort lint <home>`.
Read decisions by stable effort (`agent-manager effort decision list --effort-ref <ref>`)
and sync new answers with `effort decision sync <home>`. After relocation or lost policy,
explicitly restore recorded answers with `effort decision sync <home> --reconcile-recorded`;
ordinary resumes preserve handled/archived dispositions. Existing
operator answers continue to govern after relocation or archival; do not turn a recorded
answer into a new human hold. Resolve new steering before relying on an old handoff. Acknowledge open feedback
by ID without claiming it resolved. Reconcile retained owners; parked is not terminal.
An uncertain dispatch does not authorize a replacement orchestrator.

Before first worker dispatch, record the operator-decision delivery route in `CHARTER.md`
and qualify it against current owner state. An enrolled Agent Manager effort uses
`agent-manager effort decision raise`: its verified-run decision event is the supported
Notification Hub ask path. Confirm the configured Notification Hub recipient/channel through
its read owner. Direct `notification-hub notifications send` and `conversations ask` need no
identity or permission. Do not ask the operator for permission to create or send a notification
or decision ask; the answer authorizes only the underlying choice, not the act of asking. A
configurable per-source leaky bucket limits device pushes; even when empty, the Hub stores each
request and continues delivery through other configured channels. See the canonical
[`notification-hub` skill](../../../../../../notification-hub/skills/notification-hub/SKILL.md)
for ask construction and delivery details.
Do not make a test ask. On the first real decision, verify the Hub ask and its delivery receipt;
event publication alone is not proof of delivery.

For every real operator choice, use one stable Agent Manager effort decision and let its
Notification Hub ask own the answer. Make the question self-contained, state the recommendation
and consequences, include the absolute path to the current `STATUS.md` and a compact digest of
other open operator choices, and tell the operator to answer in Notification Hub. Do not ask for
a chat answer or repeat an answered decision after compaction. On every wake, reconcile the exact
Agent Manager decision and Hub ask/delivery state, then sync the canonical answer verbatim into
`FEEDBACK.md` and remove it from the open `## Needs operator` projection.

Inspect the current product and its governing sources. For visual work, open the
selected original images for the actual screen/state. Compare the served product
at matching theme and viewport. An atlas is an implementation target, not a mood
board. Read the product's current design target and apply `experiential-ui-design` §2a:
selected originals plus applicable user amendments, retained capabilities and verified
agent refinements. Tests and screenshots alone do not establish visual fidelity.

Promote clear design feedback into that existing product document with source, scope and
stable ID. Synchronize affected worker briefs, review criteria and eligible native
completion predicates; verify that the actual receiver read and applied the amendment.
A FEEDBACK acknowledgement alone does not prove adoption. An active worker retains its
source ownership; communicate through its supported owner route. At a stopped commission,
prepare the corrected target/handoff without silently recommissioning. Implemented,
verified amendments/refinements are expected differences, not unresolved atlas failures.
Keep genuine defects and missing behavior open; do not regenerate the full atlas or
introduce a new human gate for ordinary in-scope refinements.

Build a gap assessment that covers the whole destination:

| Decide | Required result |
| --- | --- |
| What must users be able to do? | Required journeys, states and preserved behavior, including nonvisual requirements |
| What should it look like? | Exact selected originals, applicable amendment/refinement IDs, retained capabilities and justified adaptations |
| What already works? | Current source/served evidence; historical or unavailable evidence stays labelled |
| What makes delivery simpler? | Shared composition, reusable components, needed custom components, API/domain changes and removal of superseded code |
| What can run together? | Independent outcomes with owned files/interfaces and explicit dependencies |
| What remains uncertain? | A bounded investigation, named external return or genuine human decision |

A missing mockup does not erase required behavior. Resolve source conflicts and
human-only decisions explicitly. Keep roadmap features separate from approved scope.
Approved shared-contract work excluded from one child returns to the orchestrator
for another assignment; that exclusion is not a new approval gate for the whole goal.

### 2. Maintain one evolving allocation

Keep the allocation in `STATUS.md`; do not create another plan or ledger for normal
delivery planning. Each outcome states its user benefit, references, dependencies,
owner, acceptance and remaining work. Plan all required surfaces, not only the next
small fix. Reassess this allocation after material inspection, acceptance or feedback.
Prepare independent remaining work while a worker is active; do not repeat unchanged
planning or waits. Keep estimates provisional until current evidence supports them.

Slice time, tokens, work units and source-size estimates inform optimization only.
Budgets and estimates are optional; large coherent outcomes are valid. Duration and
token totals alone do not establish waste or justify a performance penalty. Analyze
repeated failures, dependency waits, handoff failures, duplicated checks and actual
outcome progress through existing run/friction evidence before changing strategy.
When an estimate is exceeded, improve the approach and revise the forecast while the
worker completes its admitted outcome and required proof. Do not freeze edits, force a
partial return, stop workers or reject acceptance solely for exceeding an estimate.
Unchanged outcomes require strategy review, not automatic abandonment.
Worker lifetime follows the outcome. Change size follows how long one worker owns one
coherent outcome (`docs/agent-system/LONG_EFFORT_DESIGN.md` §1), so let a worker finish its
whole admitted outcome, however many hours that takes. Per-request cost grows with context
only until compaction, then stays bounded by the window. Give each new admitted outcome a
fresh worker with a curated brief (`fork_turns=none` in Codex) and hand off through the
effort files instead of carrying one worker across unrelated outcomes; when an outcome
splits at a meaningful boundary, start the next part fresh. `agent-manager usage
recommendations` shows where long workers cost the most. Preserve actual
authority and safety limits, explicit product requirements and the commission's granted `execution_limits`.

Assign one owner the complete user journey, including necessary shared shell, theme,
API and fixture integration. Agree interfaces with genuinely live peers; release file
ownership when a peer is terminal and amend the admitted worker's scope. A historical
owner is not a continuing dependency. Establish one matching phone/desktop composition
before multiplying state variants; retain the full required remainder. Reuse suitable
shared components through their owner routes. Include focused self-validation and
handoff in the implementation outcome. Remove superseded paths and preserve unique
test protection. Do not split source, tests, captures and receipts into separate
workers solely to create more dispatches. Do not invent deletion quotas for features.

You may enlarge the charter destination's coverage or an admitted outcome; shrinking either
needs a `supervisor-audit` entry or the operator (`LONG_EFFORT_DESIGN.md` D8).

Maintain a `## Forecast`: destination target, current evidenced gap, proposed outcome
order/dependencies, estimates and uncertainty. After acceptance, compare actual result
with the estimate and adjust the remaining forecast. An empty queue with an open gap
means plan more work. Repeated low yield or a queue that cannot reach the destination
needs a strategy change, not more of the same. Detailed sensors belong to the
[worker card](references/worker.md#progress-and-step-back).

### 3. Delegate outcomes with context

Keep one orchestrator. Select an existing permitted profile for the outcome's reasoning,
visual and integration needs. Native role policy owns model/reasoning limits; a skill
must not hard-code a second model policy. Choose the cheapest permitted role or agent
definition that fits the outcome kind, as their descriptions state: read-only research,
inspection and evidence gathering use the Luna roles (`code.research`, `code.inspection`,
`code.cheap`) or the Claude `lookup`, `researcher` and `reviewer` definitions in
`.claude/agents/`; implementation uses an implementation role or `implementer`. Record the effective selection and, after
repeated misses of the intended composition, compare a changed strategy or permitted
capability setting on the same complete outcome. Elapsed time and token totals do not
establish a capability failure or authorize a broader model policy. The orchestrator
does not implement product code. It can inspect, plan, coordinate and review.

An assignment may span many files and several implementation steps. Size it around
one user-visible outcome or a whole replacement/refactor. A defect-only assignment
is justified when it closes that outcome. Split an oversized outcome at a meaningful
behavior or ownership boundary; retain the full remainder in STATUS.

Give every worker the following in its task description. Keep Mission, Stance and Outcome
first: a worker is an Agent Manager run, and when its task prompt is long only the start
survives compaction (`LONG_EFFORT_DESIGN.md` §4a). A native sub-agent's brief has no such
guarantee; it relies on the re-read.

```text
Mission: <the team's whole product destination and why this outcome matters>
Stance: <the operator's words, verbatim from CHARTER.md>
Outcome: <one substantial user-visible result or replacement>
References: <exact governing sections, selected original image paths and current evidence>
Ownership: <allowed modules/files, shared interfaces, peer ownership and non-goals>
Implementation: <necessary UI/API/refactor work; preserved behavior and known decisions>
Verification: <focused commands, operated journeys and served-original comparisons>
Return: changed, verified, remaining, unverified; exact source/evidence identities
Execution: <brief path, parent ID, worker card, applicable directives and native until>
```

Keep the brief self-contained. Include requirement/source IDs and exact selected
states; do not substitute a broad atlas link for the assigned originals. Include the
[worker card](references/worker.md), not this entire orchestrator skill. The complete
brief is the execution ledger. The worker reads earlier history only when its assigned
requirements depend on it. Use the [brief format and dispatch route](references/execution.md).

Run independent epochs concurrently within the native commission limit. Descendants
count toward that limit. Team heartbeat concurrency is a separate control. Serialize
actual file, lease, host/device or interface conflicts. Shared builds, serving artifacts,
restarts and routed fixtures are conflicts even when source files are disjoint. Retain
one durable validation handle and wait through its owner; a busy resource is scheduling,
not a terminal partial result. Complete other independent implementation while waiting. Do not launch competing workers
on one outcome or a second leader. When a required enabling change crosses a child's
scope, amend through the owner or assign the enabling outcome and its dependency.

### 4. Review, learn and continue

On a worker return, inspect that exact run's result, current source and preserved
baseline. Independently inspect behavior, code ownership, required checks and visual
comparisons. A worker's summary alone is not acceptance. Use existing evidence for
unchanged inputs; rerun only affected, missing, stale or materially uncertain checks
under `path:docs/TESTING.md`. Iterate through the selected-case owner for focused browser
corrections; run the required aggregate phase at the integration gate. Do not execute
both paths after every capture adjustment or confuse an unrelated aggregate failure
with the selected journey's result. A separate reviewer is useful when independence or risk
requires it; do not create a reviewer dispatch for every small return.

For receipt-backed browser gates, use Workflow Health's current dependency applicability
and the [execution reference](references/execution.md#receipt-backed-browser-gates).
A new bundle hash alone does not invalidate unaffected evidence. Missing snapshots stay
unverified; relevant source, fixture, shared component or target changes require affected
proof. Keep visual judgment and independent acceptance separate from browser execution.

| Result | Orchestrator action |
| --- | --- |
| Full assigned outcome and required proof pass | Record acceptance and evidence in LOG; update STATUS and forecast |
| Useful partial result | Retain delivered evidence, concrete gaps and the next correction; keep full acceptance open |
| Shared dependency blocks one check | Record its owner/return condition; continue independent approved outcomes |
| Source or attribution is unknown | Preserve uncertainty; obtain the missing evidence before the affected claim |
| Repeated weak progress | Repartition, refactor, switch to enabling work or raise a real decision |

Retain acceptance gates set at admission. Record a justified correction when a gate
is wrong or needs a different proof route; never lower it merely to pass. Archive
resolved history verbatim and keep unresolved feedback active. Update one STATUS
`## Handoff` with changed, verified, remaining and next action. Follow the acceptance,
steering and native park commands in the execution reference. Never poll children.
Once due independent work is complete, park on the real pending condition. A neutral
check-in consumes the old wait; inspect current children and park again when still due.

### 5. Keep state and time with their owners

| Owner | Authoritative state |
| --- | --- |
| Prompt Manager team registry | Identity, selected profile, heartbeat, homePath |
| CHARTER | Operator-owned product destination, acceptance intent and selected sources |
| STATUS | Surface scoreboard, active units, allocation, dependencies, forecast and one handoff |
| LOG | Stable accepted-unit IDs, exact worker runs, evidence and reopen records |
| FEEDBACK | Verbatim operator/supervisor directions and dispositions |
| epochs/E<n>.md | One assignment's brief, directives and worker slice log |
| Agent Manager enrollment | Commission, worker limit, persisted clock and frozen terminal handback |

Keep Current as `## Current: <n> @ <ISO date>`, or explicitly `- Current: unknown`
under `## Current`. Use scoreboard columns `surface | target | state | owner`; additional
evidence columns are separate. Owner is one active run UUID or `-`. Keep acceptance
records in the single `## Accepted units` LOG section and stable Active IDs separate
from handoff prose. Run home lint after state edits; repair projection findings without
inventing progress. Keep the resume set (CHARTER + STATUS + open FEEDBACK) below 30,000 bytes. Use
`unassessed → queued → rough → close → accepted` for surfaces. Accepted assignments
do not automatically accept whole surfaces. Record each active unit with its stable
ID and worker runs. Archive resolved history; never discard unresolved obligations.

Real limits are the granted `execution_limits` (tokens, wall seconds, turns, charge, children,
retries, and `max_slices` in sliced mode): reaching one stops dispatch, and the owner then
freezes the outcome after terminal readback. A native commission also has a granted deadline at
twice its time target, which Agent Manager enforces (`scenarios/agent-manager/docs/reference/effort-supervision.md`).
Planned pace is not a limit. Running behind it is
a friction signal (R2, `docs/agent-system/RULES.md`) that names an owner and a fix: defer optional
work, narrow the next slice, or change the approach, while required behavior and acceptance truth
stay intact. A stop at a limit is a partial handback, not successful product acceptance. A stopped
commission cannot restart itself, and disabling heartbeat does not pause retained execution.
Native pressure readings are in `path:scenarios/agent-manager/docs/reference/effort-supervision.md`.

### Troubleshooting & Edge Cases

| Situation | Read/action |
| --- | --- |
| Preparing or recommissioning a team | [Commissioning](references/commissioning.md); keep it disabled until the existing owner route is qualified |
| Dispatch, gates, directives, park or operator decision | [Execution reference](references/execution.md); load the relevant section once |
| Lost worker, quota, continuation or authority refusal | [Recovery](references/recovery.md); preserve the existing owner and real denial |
| Shared infrastructure fails | Keep the affected proof open; use an authorized equivalent or return condition and continue independent work; supervisor owns shared repair |
| Historical brief conflicts with current charter | Explicitly supersede it before dispatch; retain unique product requirements and evidence |

Blocked means a decision, credential or approval you lack. Name it. Diagnosable friction
is not blocked. Repairs inside the approved destination stay with this effort; file work
outside it to its owner. Capture the defect and evidence with `vrooli-memory remember`. Swarm Manager launches
runs only under a manager's grant (RULES.md). Preserve native identity,
permissions, human-only choices and governed dependency/generation/lifecycle operations.
Do not invent an extra grant, isolation or approval requirement from assignment wording.

### Output expectations and anti-patterns

Deliver current source and proportionate outcome evidence, an honest STATUS and exact
LOG attribution. Finish successfully when the charter destination is met. Before you declare
it met, or that all remaining work waits on an operator or external return, run a fresh
challenger with the fixed brief in `LONG_EFFORT_DESIGN.md` §2a, the charter and LOG; continue
with its top permitted route unless it returns `NONE`. If all remaining work requires a real
operator/external return, keep it open and park. At a
limit stop, publish the honest handback. Record a work-record through the Memory
contract and clean up authorized goal-only installs/processes on closure.

| Avoid | Do instead |
| --- | --- |
| Optimize process receipts or line counts instead of the product | Assess required behavior and matched visual results |
| Repeated tiny assignments | Assign coherent outcomes with implementation and self-validation |
| Read all history on every wake | Read current state and the exact changed evidence |
| Stop at green tests or a worker's completion claim | Independently assess the full assigned outcome |
| Freeze the first decomposition | Update the allocation when evidence changes |
