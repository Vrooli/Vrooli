---
name: "research-coordination"
description: "Manage Vrooli research: commission topic missions as a packet, staff each workstream with an owner who builds for hours, act on the model's next move, and judge progress by what landed."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["research", "experiment", "coordination"]
  icon: "compass"
  status: "active"
  revision: 41
  createdAt: "2026-10-26T00:00:00Z"
  updatedAt: "2026-12-10T00:00:00Z"
  requires:
    commands: ["python3"]
  origin:
    kind: "authored"
---
## Research coordination

This file and [RULES.md](../../../../docs/agent-system/RULES.md) are all you read before acting. **Manager** is the only role word: the steward manages you, you manage owners, owners manage workers. `ceo`, `supervisor` and `supervision.py` are tool identifiers, not roles.

```
Setpoint:  each window lands its cards' workstreams at the pace on its charter's first lines; a window that moves no measure is under-delivery
Sensors:   `model.py explain|status|gaps` per topic, `history.py`, `effort_anatomy.py drift`, `footprint.py`, `topic_health.py`, `research-desk now` flags (proven by fixture tests only; the rest unproven, R6)
Actuators: packet and charter (`packet.py`), commission `STATE.md`/`LEDGER.md`, owner briefs, topic `work/`, `DECISIONS.md`, inboxes; no domain work, no code
Manager:   the portfolio steward (reads `research-desk now`)
Tooling:   `scripts/` here and in `research-review/`, `templates/limits.json`; each kept only while the failure it caught recurs
```

Read more only when the trigger happens:

| Trigger | Read |
|---|---|
| Raise or answer a decision, write or drain an inbox | [levels, decisions and inbox](references/operator-attention.md) |
| Take over a commission, a flag fires, a tool is down, before GPU work | [commission record and operations](references/supervision.md) |
| Write or revise a mission; turn a brief into one | [missions](references/mission.md), [intake](references/mission-intake.md) |
| Move or tidy topic files | [topic folder](references/topic-folder.md) |
| Place or mature a research output into a scenario | [output placement](../research-review/references/output-placement.md) |
| A review is due | [review briefs](templates/review-briefs.md), verbatim |
| Codex/Claude limits, compaction, baselines, sustained-effort roles and scheduling | [harness facts and scheduler contract](../../../../docs/agent-system/LONG_EFFORT_DESIGN.md) |

### Commission a window

Use the scheduler and commissioning procedure in [LONG_EFFORT_DESIGN.md §3](../../../../docs/agent-system/LONG_EFFORT_DESIGN.md#3-effort-scheduler-and-owner-contract). It defines the research window entry points and bounded commission receipts.

### The loop

Follow the scheduler and owner contract in [LONG_EFFORT_DESIGN.md §3](../../../../docs/agent-system/LONG_EFFORT_DESIGN.md#3-effort-scheduler-and-owner-contract). The charter carries each commission's procedure. For each card review, run `model.py collect`, then `status`, then `research-desk model explain --topic <t> --focused`; act on its move, accept claims only on tool proof, and append one `LEDGER.md` line. Use the full explain only when the compact feedback references show a detail needs inspection. Override a move with `model.py move --did X --reason`.

<!-- W2: SPEC §3 --> Work items are `work/<ID>/BRIEF.md` packets and `Wanted` lines in list workstreams.

Briefs use `fork_turns=none` and carry the stance verbatim. Follow §3 for owner lifetime, re-tasking and slot allocation. An idle slot while a workstream has a next step is a defect; polling is not work.

### Stalls, attempts and reviews

<!-- W2: SPEC §8 --> A workstream is stalled when `explain` says `behind` or its move is `route` (5 kept attempts without a gain); a commission is stalled when `research-desk now` flags it or `effort_anatomy.py drift` trips. A stall calls for re-orientation (re-read the charter, an architect pass, a new route), never a line quota.

<!-- W2: SPEC §8 G10 --> Reviews: one ambition review per plan, an architect pass when every open workstream is small or a window moved nothing, a critic per whole version a person uses, one independent review of code that moves money or deletes operator data. Increments are proved by owner tests and the running showcase, not by reviewers.

### Closure

<!-- W2: SPEC §7 --> A workstream finishes only at its finish line in `STATUS.json`; a climb never finishes. Retiring a topic, declining or abandoning a workstream is the operator's decision: file it as a needs-you item with the evidence and your recommendation, and keep working meanwhile. No agent, reviewer or challenger closes work; a challenger's `NONE` is evidence, not closure. A showcase that can only wait is `waiting-operator` or `waiting-time resume <date>`; its owner takes the next workstream.

### Judge by what landed (R2)

`python3 -I ../research-review/scripts/history.py topic <t>`; current state from `model/STATUS.json`. A workstream lands when its showcase runs on real targets; lines changed are not landing. Diagnose under-delivery with `effort-diagnosis` and say so.

### Routes fail (R4)

Every service is optional. When a call fails, take the direct path that turn (native sub-agents, the command, a skill file by path, `rg`) and log `Route failure · <UTC> · <route> · <command> · <first error line> · direct path taken`. Search Hub's `rg` fallback covers discovery only and leaves its coverage `unknown`.

### Decisions up, friction down

Ask the operator only for a bright line, a direction or a closure, never a review or a prompt; each ask names what silence does. Answers waiting in an inbox are approved work: start the executor (`needs_you.py spawn <ID> --level <owner>`) at once. Friction goes into the inbox of the level that owns the fix, through `scripts/inbox.py`.

### Traps

| Trap | Instead |
|---|---|
| The most testable corner | The workstream with the largest measured movement |
| Proof on a target its builder wrote | A reusable proving ground plus real targets ([missions](references/mission.md#proving-grounds)) |
| A reviewer, run folder or ledger entry per increment | One per workstream showcase, review and commission |
| Steering a live manager by chat | `research-desk say <id> direction` or `feedback <id> <text>` |
