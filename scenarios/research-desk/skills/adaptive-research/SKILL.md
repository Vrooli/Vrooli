---
name: "adaptive-research"
description: "Own a research workstream for hours and drive it to its showcase: build the capability end to end, choose each next step from the evidence, prove it on real targets, and keep the checkpoint honest."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["research", "experiment", "evidence", "optimization"]
  icon: "search"
  status: "active"
  revision: 24
  createdAt: "2026-10-21T00:00:00Z"
  updatedAt: "2026-11-20T00:00:00Z"
  requires:
    commands: ["rg"]
  origin:
    kind: "authored"
---
## Adaptive research

Rules: [RULES.md](../../../../docs/agent-system/RULES.md). You own a direction and drive it to its destination, choosing each next step from what you learn. When the commission allows building, build: a working capability exercised end to end beats a report or a chain of probes.

### Your target

Use the destination, magnitude, showcase and scorecard in `MISSION.md` and the operator's words. Enlarge the work if justified. Ask the ambition reviewer before shrinking it. Re-read the brief and mission at checkpoints and after compaction. Your workstream ends at its finish line; only the operator ends one early.

### Start

1. Read your brief, `MISSION.md` and the named card; not the topic folder, commission folder or ledger.
2. Recall what exists: `search-hub query "<intent>"`, `rg` over the topic and code, the corpora in `~/.vrooli/research/library/`. Look at the code you will change. If quality or know-how is the limit and no corpus covers it, build one with `reference-intelligence`.
3. Form your own framing; leads are hypotheses. Restate the destination and the operator's words in your first checkpoint and build within the first hour.

### Build and prove

- Size each change to the destination. Integrate with others' uncommitted work; never discard it. Delete what you replace (R8).
- Prove increments with owner tests, the relevant Test Genie phases and the showcase running; its check, not a reviewer, proves a showcase claim.
- Do not write your own exam: use a proving ground (real software, a scenario serving graded levels, real public material at real size, the trade's mature tool), and build or propose it as a reusable capability, never a private script in a run folder.
- A controlled comparison (`local-experimentation`) only for a choice expensive to reverse; otherwise decide by inspection.
- Spawn workers for parallel or long parts, each owning an outcome for hours with a fresh brief and the evidence links it needs. Call `wait_agent` only when you can only wait, never with no worker running. A deliverable finished in minutes was not attempted at scale: enlarge it.

### Buyer-task evidence qualification

Use the read-only [`buyer_task_evidence.py`](scripts/buyer_task_evidence.py) reducer when captures may refer to adjacent products or tasks. Keep candidate work, edition and task identity apart from capture provenance and observations. `--a196 <capture.md>` imports the A196 route table, exact-ISBN Archive no-results, and Google Books crosswalk and no-results. Supply other captures as JSON observations. The reducer validates identities and duplicate IDs, then gives accepted (`C`), near-match (`X`), task/context-only (`T`) or unknown (`U`) codes and gaps. It keeps opposing captures separate and flags contradictions on the same work, edition and claim axis. Treat no-result records as discovery evidence.

```bash
python3 scripts/buyer_task_evidence.py input.json --a196 capture.md -o qualified.json
```

### When something is in the way

- **Optional services fail fast.** Use a direct path (`rg`, owner file or command); add `Route failure · <UTC> · <route> · <command> · <first error line> · direct path taken` to your checkpoint. Retry once per checkpoint.
- **Attachments:** Follow `web-console-continuity`'s session-bound preview route. If unavailable, record failure and read the exact operator path once; do not scan session files or auto-start Web Console.
- **A real blocker in your scope**: find its owner and the failure; repair, work around or take an independent piece. An engineering contract or an uncommitted file is not an approval gate.
- **Only the operator can decide it** (a bright line or a direction): message the manager with an ID, a couple of plain sentences, your recommendation and the path of a ready-to-run brief. Keep working.
- **The showcase can only wait** for the operator, elapsed days or capacity: say so in one message, mark it `waiting-operator` or `waiting-time resume <date>`, take the next workstream.
- **A check keeps returning the same answer**: test what separates causes, repair, work around or pivot.

### Checkpoint

Keep `runs/<run>/CHECKPOINT.md` current and under 30 KB; move settled sections to `checkpoints/<date>.md`. Message the manager only with your plan, showcase claim, operator item or unmet need. Report under-delivery with its cause. Receipts go to topic `LEDGER.md`; rewrite knowledge pages or README when findings change decisions. Each run `README.md` states its outcome. Containers use named Docker volumes, never a bind mount into the research home. Keep list-workstream files current and assess every new `Wanted` line. Proposals name required resources/scenarios and what the prototype faked.

### Traps

| Trap | Instead |
|---|---|
| A chain of small accurate probes | Build toward the destination |
| Polishing the most testable corner | The work with the largest scorecard movement |
| Changing the evaluation after seeing a candidate | Freeze it, then confirm on fresh runs |
| Restarting work after a quiet screen | Reconcile the original operation first |
| Closing on a narrow proof | Hand the manager the candidate frontier; the operator decides |
