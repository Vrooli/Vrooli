# Commission records and monitoring

Read when you run or take over a commission. The charter carries the unit loop.

## The commission record

`cohorts/<id>/` holds the charter (`README.md`, stable, about 25 KB at most), `STATE.md` (one page, overwritten each review: `Manager:` line, commission and session IDs, `Goal: <status>`, `Needs you` first, then per card status, owner, last measured change, waits, next review), `LEDGER.md` (append-only, one entry per unit, read by section) and `OPERATOR.md` (the operator's steering and the desk's delivery records; written only by them). Owners never read the folder; their brief carries their card. One writer per file.

`research-desk now` and `commissions --json` flag an open window with no `STATE.md` after an hour, no writes after its first 15 minutes, or `Goal: active` while paused or blocked. Follow the charter at wind-down and set the `Goal:` header to `ended` or `paused`. The desk issues wind-down after an unproved hard midpoint or near allowance end. It pauses goals that stay active through the closeout grace. It retries eligible model errors and escalates the rest to the steward (Research Desk SYSTEM §6).

## States

A commission is `prepared` (packet only), `active`, `closing` (no new admissions; every row checkpointed) or `closed`; a new window gets a fresh ID and clock. A study row is `queued`, `dispatching` (never resubmit until its outcome is known), `dispatch-uncertain` (hold only this row), `active`, `paused`, `blocked` (only a human-owned decision with no safe alternative), `ended` or `not-started`; its result is `pending`, `complete`, `partial` or `no-result`.

Every observation keeps its source and time. A field you could not read is `unknown`, never `idle`, `stopped` or `failed` (R6). One row's uncertainty never stops the others.

## Footprint

Owners stop every resource, service and model they start. A written rule did not prevent a model holding 7.5 GiB for nine hours, so the check is mechanical: `scripts/footprint.py snapshot` once before the first owner, then `diff --baseline B --keep-file K` at every review, before every owner message and before GPU work. It prints what runs now that did not at the baseline and exits 1 while a line remains; it stops nothing. Each owner lists what it starts under `Started` and stops only its own lines; the manager stops lines whose starter ended and writes unclaimed ones into the keep file. `NOT CHECKED` is not clean. Refused admission: run the check first, wait through the owner or use a fleet node, staff other work. Capacity never closes a run.

## Monitoring

Health says a service answers, not that its feature works; friction says agents hit a problem, not that the service caused it. A missing signal is `unknown`, not "no friction".

| Need | Tool | Direct path |
|---|---|---|
| Tools down or `unknown`, who is affected, the fallback | `python3 -I scripts/topic_health.py [--topic T --friction]` | `TOOLS.md`; `vrooli scenario status <s> --json` |
| Selected Search Hub owner's readiness | `search-hub federation provider-status <provider_id>` and the actual owner operation | Follow the Search Hub route in the coordination skill. |
| Plans that stopped steering | `research/plan-health` | `work/README.md` |
| Throughput: landed, stalled, hours | `python3 -I ../research-review/scripts/history.py portfolio` | Ledgers, `MISSION.md` status cells |
| Live owner runs, event gaps | `program-runtime.research-supervision-read`; `effort_anatomy.py drift` | Owner checkpoints |

Each reports a down dependency as `unknown` with its fallback, never a verdict that stops work. A program's home is the research home's `programs/` or a topic's `programs/`; add one only after the same repeated read appears twice (R10).
