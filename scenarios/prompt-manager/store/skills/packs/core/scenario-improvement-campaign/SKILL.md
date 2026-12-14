---
name: "scenario-improvement-campaign"
description: "Implement successive improvements toward an approved scenario contract or explicit maturity target within one engagement, using scenario improve judgment and provider evidence rather than per-repair backlog approvals."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["scenario", "development", "maturity", "self-improvement"]
  icon: "list-checks"
  status: "active"
  targetToolId: "run-agent"
  revision: 14
  createdAt: "2026-05-29T00:00:00Z"
  updatedAt: "2026-11-06T23:45:00Z"
  requires:
    scenarios: ["prompt-manager", "test-genie"]
    commands: ["prompt-manager skill read", "test-genie runs", "vrooli scenario test"]
  origin:
    kind: "authored"
---
## Practice focus: Scenario Improvement Campaign

Implement and verify successive improvements inside the caller's authorized
engagement. Let the scenario improve skill choose the concern; let owner evidence
establish the result. One coherent repair needs no campaign machinery of its own.
Use the selected work shape as the source of authority; never manufacture a plan
merely because the campaign is long-running.

Required reading:
- `path:docs/agent-system/SCENARIO_DEVELOPMENT.md` — target, authority, and completion.
- `path:docs/TESTING.md` — proportionate validation and durable waits.
- `prompt-manager skill read improvement-do-and-dont` — anti-gaming rules.
- `path:docs/agent-system/LONG_EFFORT_DESIGN.md` when the engagement runs for hours: its
  rules on turns, compaction and closure apply to this loop.

Load `<scenario>-improve` for scenario-contract work. Load `scenario-work-ladder`
for an explicit maturity review. Load implementation-plan execution when working
an actual plan; it is not a prerequisite for every repair.

When Swarm supplies a plan-backed item, use its accepted canonical plan, item
limits and execution checkpoint. The item runs in one of two execution modes.
In sliced mode the `swarm-manager/phased-plan-drain` workflow gives you one
slice at a time with an independent review after each. In goal mode you hold
one Agent Manager run under a harness goal composed by `harness-goal-authoring`,
with no per-session reviewer; Swarm's finalization reviews the item afterwards.
This skill owns the improvement loop in both modes: it selects the next in-scope
repair and reports evidence. Agent Manager owns the run journal and grant
accounting. Target or grant amendments remain operator decisions. Do not create
a second approval for an ordinary repair, and do not treat a slice result, a
harness "met" verdict, or a workflow terminal result as the operator's final
acceptance.

### 1. Resolve the engagement

Identify the approved target, work identity, permitted changes, effects, budget,
and acceptance policy. An explicit operator instruction may supply these before
typed mandate admission exists; do not claim an owner receipt. Workflow-launched
agents retain their actual grants, including fixed slice boundaries.

| Requested outcome | Evidence and stopping condition |
| --- | --- |
| Develop against a scenario contract. | Applicable evidence for every required outcome under the approved policy. |
| Reach a named maturity target. | The provider-owned target and evidence, not a copied ladder or local score. |
| Fix a bounded defect. | Use the owning repair method directly; do not expand it into a campaign. |
| Explore within a bounded investment. | Return findings and remaining work at the agreed limit, not a full-development claim. |
| Run a long delivery goal continuously. | Make it a research topic (`research-coordination`); apply only this skill's evidence judgment inside a workstream. |

A profile prioritizes work; it cannot redefine completion. Do not default to zero
findings or a comprehensive green suite for ordinary development.

### 2. Establish target and evidence

Read approved artifact contents and existing scenario problem evidence. Use
declared sensor programs, owner reports, and relevant Test Genie findings. Keep
observed behavior distinct from desired-state documentation.

Use `scenario-skill-setup` when setup is absent and setup work is authorized.
An undecided product target still requires an operator decision.

Treat the setpoint board as an observer, not as the mechanism that creates
evidence. For every required row, locate the owner-backed producer that can emit
a current receipt. Build or repair a missing producer only when it is a reusable
instrument: it runs from one command, a gate uses it, and later work reuses it.
Otherwise record the row as unverified with its reason and continue with
authorized work. Never report an unverified row as a pass.

Separate required outcomes from diagnostic ranking signals using the approved
contract. An unavailable optional friction report does not prevent a known,
authorized repair. An unavailable required measurement remains an unmet obligation.

Use `scenario-work-ladder` for upstream disagreements or layer selection. A known
local defect can take its scoped route without a complete readiness audit.

### 3. Implement one coherent intervention

Entry: an unmet outcome and a permitted intervention are identified.

1. Select the next unmet outcome using scenario priorities and evidence validity. Size the
   intervention to the mechanism behind the outcome (every caller, the shared owner, the old
   path deleted), not to the smallest edit near the symptom.
2. State the expected result and the observation that can falsify it.
3. Check the change against the active grant.
4. Load the method that owns the repair.
5. Change implementation, tests, and affected documentation within scope.
6. Run focused checks that distinguish success from the observed failure.
7. Checkpoint the result and choose the next intervention from the new evidence. Under a
   native goal, end the turn after the checkpoint so the harness re-presents the objective
   (`LONG_EFFORT_DESIGN.md` D4); without one, continue in the same turn.

Exit: retain a supported result or a rejected hypothesis with its evidence.
When the observation falsifies the hypothesis, revise it before another attempt.
Validation commands must terminate or be diagnosed: at checkpoint, account for
pending operations and owned child processes instead of abandoning them.

Use `scientific-debugging` when the cause is uncertain. Repair sensors, programs,
resources, and shared packages at their owners. Do not create private dependency
workarounds to fit an inaccurate scope estimate. Request amendment when the actual
grant excludes the needed repair.

Use a subordinate plan when it helps or the mandate requires it. Do not create
another Swarm approval for each implementation choice or rewrite an active plan
each cycle. Use its owner's log and revision rules.

### 4. Verify and checkpoint

Use `vrooli scenario test <scenario> --phases <relevant-phases>`, selecting actual
owner phase names. Follow `docs/TESTING.md` for pending work; wait on its identity
instead of polling or replaying it.

Record evidence references, valid before/after readings, changed areas, remaining
obligations, decisions, pending operations, and known budget use. Use the active
owner's log and shared Memory contract. Keep output with its producer and avoid
duplicate automatic capture or copied finding ledgers.

Architecture Cartographer may supply optional ranking or an existing campaign
projection. It is not the work authority; its unavailability does not require
another tracker. Discover its current contract before using that path.

Retain broad advisory failures. A credible failure of the promised outcome remains
unfinished. Missing historical evidence never justifies replacing shared-worktree
contents. Do not change a floor or suppress a finding to manufacture success.

### 5. Continue or return

| Evidence and authority | Next action |
| --- | --- |
| In-scope outcomes remain and useful work is possible. | Continue; do not request approval for each repair. |
| You judge that no useful in-scope work remains before the budget ends. | Run a fresh challenger with the fixed brief in `LONG_EFFORT_DESIGN.md` §2a, the mandate and the board; continue with its top permitted route unless it returns `NONE`. |
| A specific action needs another target, grant, or budget. | Request amendment; continue independent authorized work. |
| Owner operation pending. | Attach to its wait and preserve identity. |
| Budget exhausted or authority revoked. | Stop new effects and return an honest checkpoint. |
| Required outcomes have applicable evidence. | Return the assessment for the configured final disposition. |

Swarm closeout and Git/publication effects require their actual authority and owner
operations. A harness success signal cannot override an unmet product obligation.

### 6. Troubleshooting & Edge Cases

| Situation | Response |
| --- | --- |
| Old improve guidance requires every repair to be filed. | Apply the active mandate and repair obsolete guidance within scope rather than duplicating work. |
| Required sensor is unavailable. | Repair it only if it is a reusable instrument (§2); otherwise record the row as unverified and continue. |
| A provider finding appears wrong. | Test expected provider behavior and repair an authorized rule defect instead of suppressing the finding. |
| Restart or compaction loses context. | Re-read the mandate or charter and the owner checkpoint before the next intervention; do not infer prior success from a summary. |
| No valid authority can be recovered. | Preserve work and request it before further effects. |
| An optimization changes acceptance semantics. | Preserve the target and request amendment. |

### 7. Output expectations

| Anti-pattern | Why it fails | Response |
| --- | --- | --- |
| Convert every repair into another approval request. | Delegated development becomes work intake. | Keep in-scope repairs under the current engagement. |
| Optimize a diagnostic score as if it were acceptance. | The agent changes the destination. | Evaluate the approved required outcomes. |

Report delivered outcomes with evidence, limitations, unmet obligations, approach
changes, and the next action. Completed investigation, filed work, or a passing
wrapper is not a completed development mandate.
