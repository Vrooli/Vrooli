# Commission record and operations

Read when you take over a commission, a flag fires, a tool is down or before GPU work. The charter carries the loop.

## The record

`cohorts/<id>/` holds the charter (`README.md`, stable, about 25 KB at most), `STATE.md` (one page, overwritten each review: `Manager:` line, commission and session IDs, `Goal: <status>`, `Needs you` first, then per card status, owner, last measured change, waits, next review), `LEDGER.md` (append-only, one entry per review, read by section) and `OPERATOR.md` (the operator's steering and the desk's delivery records; only they write it). Owners never read the folder; their brief carries their card. One writer per file.

`research-desk now` and `commissions --json` flag an open window with no `STATE.md` after an hour, no writes after its first 15 minutes, or `Goal: active` while paused or blocked. The desk issues wind-down after an unproved hard midpoint or near allowance end, pauses goals still active after the closeout grace, retries eligible model errors and escalates the rest to the steward (Research Desk SYSTEM §6). At wind-down set `Goal:` to `ended` or `paused`. Without a closeout contract, `closeout.py settle` records how it ended; `landing.py write` makes a workstream bindable.

Desk down at launch: in a fresh Codex session send `STANCE-MESSAGE.txt`, wait for "ready", then `KERNEL.txt` as the `/goal`.

## States

A commission is `prepared` (packet only), `active`, `closing` (no new admissions; every row checkpointed) or `closed`; a new window gets a fresh ID and clock. A study row is `queued`, `dispatching` (never resubmit until its outcome is known), `dispatch-uncertain` (hold only this row), `active`, `paused`, `blocked` (only a human-owned decision with no safe alternative), `ended` or `not-started`; its result is `pending`, `complete`, `partial` or `no-result`.

Every observation keeps its source and time. A field you could not read is `unknown`, never `idle`, `stopped` or `failed` (R6). One row's uncertainty never stops the others. Never wait on an agent when no worker is running.

## Footprint

Owners stop every resource, service and model they start; a written rule did not stop a model holding 7.5 GiB for nine hours, so the check is mechanical. `scripts/footprint.py snapshot` once before the first owner, then `diff --baseline B --keep-file K` at every review, before every owner message and before GPU work: it prints what runs now that did not at the baseline and exits 1 while a line remains; it stops nothing. Each owner lists what it starts under `Started` and stops only its own lines; you stop lines whose starter ended and write unclaimed ones into the keep file. `NOT CHECKED` is not clean. Refused admission: run the check, wait through the owner or use a fleet node, staff other work. Capacity never closes a run.

## Monitoring

Health says a service answers, not that its feature works. A missing signal is `unknown` with its fallback, never a verdict that stops work.

| Need | Tool | Direct path |
|---|---|---|
| Tools down, who is affected, the fallback | `python3 -I scripts/topic_health.py [--topic T --friction]` | `TOOLS.md`; `vrooli scenario status <s> --json` |
| Selected Search Hub owner's readiness | `search-hub federation provider-status <provider_id>` and the owner operation | `scenarios/search-hub/skills/search-hub/SKILL.md` §6 |
| Plans that stopped steering | `research/plan-health` | `work/README.md` |
| Throughput: landed, stalled, hours | `python3 -I ../research-review/scripts/history.py portfolio` | `model/STATUS.json`; dated `MISSION.md` cells |
| Live owner runs, event gaps | `program-runtime.research-supervision-read`; `effort_anatomy.py drift` | owner checkpoints |

Add a program (home: the research home's or a topic's `programs/`) only after the same read repeats twice (R10). Managed actor identity and Optimize renewal: [managed supervision](supervision-managed.md).
