---
name: "research-review"
description: "Audit and restructure research topics against operator intent, verify landings and owner readiness, update plans and risks, and record operator verdicts."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["research", "review", "audit", "missions", "planning"]
  icon: "clipboard-check"
  status: "active"
  revision: 5
  createdAt: "2026-11-11T00:00:00Z"
  updatedAt: "2026-11-20T00:00:00Z"
  requires:
    commands: ["python3", "rg"]
  origin:
    kind: "authored"
---
## Research review and topic audit

Follow [RULES.md](../../../../docs/agent-system/RULES.md) R2 and R7. “Audit <topic>” means restore operator intent, reduce reading and verify movement.

Research home `H` = `~/.vrooli/research`; scripts are in `scripts/`; file grammar in `scenarios/research-desk/docs/reference/FILE-CONTRACT.md`. If a service fails, read the files.

### Who decides

A review settles every question inside a topic's scope itself (a split, a merge, scope, order, what to cut): the mission and the operator's words already decide it (R5, R9). A question that needs the topic's manager goes to that topic's `INBOX.md` with `scripts/inbox.py` (`--from review`), not to the operator. Only a bright line (spending, outside contact, secrets, unrecoverable deletion) or a direction (what the end state is) becomes a needs-you item, with `If silent: <default> on <date>` ([operator attention](../research-coordination/references/operator-attention.md)). Never open an ask about a topic's internal scope.

### What farce and clutter look like

| Sign | How you see it |
|---|---|
| Busy without landing | `history.py topic T`: hours and repo lines up, current landing state from `model/STATUS.json` (legacy topics from `MISSION.md`), scorecard "none moved" |
| The mission shrank | Intent paraphrased; End state hedged; workstreams under 20 hours; a dimension no workstream moves; a cold owner's first scope smaller than before |
| Entry files a newcomer must wade through | `audit.py measure T`: MISSION over 20 KB (the launch limit), README a log, many top-level files |
| Knowledge organised by run | Findings only in checkpoints and the ledger; no page says what is true now |
| Stale current claims | Pages disagree; `active` with nobody on it; a `waiting-time` row past its `resume` date |
| Lost operator concerns | Said twice, no feedback record shows the recurrence |
| Words put in the operator's mouth | An agent-written verdict or "operator stance" used to narrow the mission |
| Idle behind asks | `waiting-operator` rows the mode already authorizes, or asks already answered |

### Audit a topic

1. **Measure before.** `python3 -I scripts/audit.py measure T --out <review>/T.before.json`; read `history.py topic T`. For model topics, its landed state comes from `model/STATUS.json`; the dated `MISSION.md` status cell supplies the historical date when present.
2. **Read the intent.** The operator's verbatim words in `MISSION.md`, the topic's feedback and inbox, verdicts in `H/reviews/*/VERDICTS.md` naming `T`.
3. **Diagnose.** For a topic that moved nothing, name the cause in the setup (mission, card, brief, route, capacity, management), not the owners' account (`effort-diagnosis` when unclear). No runs: "no history: nothing to diagnose".
4. **Restructure** to the common shape ([topic folder](../research-coordination/references/topic-folder.md)): README one screen; MISSION keeps operator words, end state, scorecard and workstreams, history moves to `history/` and receipts to `LEDGER.md`; the next commission's work becomes ready-to-run briefs in `work/`; knowledge rewritten by subject. Superseded pages move to `history/`; nothing inside `runs/` moves. Before a move, `rg -lF <name> H`, fix links, leave a pointer.
5. **Measure after.** `audit.py measure T --out <review>/T.after.json`, then `audit.py compare <before> <after>`. Preserve operator words, End state, showcases and scorecard. Replay with a fresh owner. Compare the proposed first checkpoint with its predecessor and undo any move that shrank scope.
6. **Record** `H/reviews/<id>/REVIEW.md`: every move as `from → to`, the before/after table, the diagnosis, what you left for the topic's manager.

### Output placement and maturation

Audit where the topic's outputs actually live using [output placement](references/output-placement.md) and `python3 -I scripts/output_audit.py --runtime-home ~/.vrooli`. Product and media outputs (books, workbooks, videos, copy, images) should mature into the owning scenario's declared storage with a `.deliverables` record and review surface; the topic keeps runs, provenance and knowledge pointers, not the only retained copy. A research-owned deliverable for a managed kind is a migration candidate, not a deletion. A gap with no owning scenario is an ecosystem-fit proposal or owner brief. Never bulk-move bytes; use the owner's writer and `deliverable_records.py register|relocate`.

### Plans and risks

Keep `work/README.md` honest: next briefs in order and ready, risks with their last review date. A risk that fired, a stale starting point, a workstream with no brief or a showcase past its resume date is the manager's next task. `program-runtime research/plan-health --json` reads this across topics; else read the files.

### Operator review

When the operator asks to review selected topics: gather per topic `mission_check.py H --topic T --json`, the commissions that touched it and `history.py topic T`; open every claimed landing (it exists, runs, matches the showcase; otherwise "claimed, unverified"). Write `H/reviews/<id>/REVIEW.md` (Landed, Claimed but unverified, Open, What failed organisationally, Decisions needed, Next commission). For work the operator judges by looking (media, screens, comparisons), also write `REVIEW.html`, one self-contained page beside it whose media links stay relative inside `H`; the desk opens it sandboxed, without scripts. Record the operator's verdicts verbatim, appended only with `inbox.py verdict H/reviews/<id> --topic <t> --source "<Hub answer id | OPERATOR.md line | chat session and UTC>" --body-file F`; stance quoted in a brief is never a verdict. For a live topic, put under **Direction for live commissions** the exact entry to apply with `research-desk say <id> direction`. Apply authorised changes the same day, never shrink ambition, and re-run `mission_check.py`.
