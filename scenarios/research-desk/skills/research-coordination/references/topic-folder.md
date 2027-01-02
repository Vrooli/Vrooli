# The topic folder

[`research_hygiene.py`](../scripts/research_hygiene.py) checks and renders [topic-layout.json](topic-layout.json). [Product and media outputs](../../research-review/references/output-placement.md) move to scenario storage and `.deliverables` review. Keep run and provenance links here.

## Repeated rehearsals

Before creating another full checkout, measure the current run and check free space. Reuse a clean workspace when isolation permits. For parallel or isolated builds, record which workspace holds unique changes, which outputs prove the result and how to regenerate the rest. At each handoff, retire finished disposable environments through their owner and carry forward the size and reason for each remaining copy.

At closure, run `python3 -I archive.py plan --topic <topic>` from the coordination scripts directory. Review the largest entries first. Single-link bytes count allocated blocks in regular files with one link. They exclude shared Git packs and can include unique work. Moving a tree on the same disk saves space only through deduplication or later authorized retention. Follow the [research storage policy](../../../../../docs/internal/research-experimentation/STORAGE.md) for closed runs. Keep live, paused and referenced work intact.

## What goes where

Require only `README.md` and `MISSION.md`. Skip empty files. Add pages in `knowledge/`.

<!-- layout:topic:start (generated) -->
- `README.md`: Where the topic stands and the next proof; one screen.
- `MISSION.md`: The operator's words verbatim, end state, scorecard, workstreams (mission.md).
- `model/`: Computed workstreams, measures, finish lines and readings (docs/concepts/MODEL.md).
- `CURRENT.md`: Live state when README.md cannot hold it.
- `INBOX.md`: Messages for an agent that is not running; only through scripts/inbox.py.
- `DECISIONS.md`: Open operator decisions, each with a work/<ID>/ packet; answered ones go to history/.
- `LEDGER.md`: Dated receipts, newest first.
- `TOOLS.md`: Capabilities whose failure changes the work, each with a Fallback:.
- `OPERATOR-WORDS.md`: Longer verbatim operator quotations; private to search.
- `REVIEW.md`: The latest research review.
- `REVIEW.html`: Its visual companion.
- `feeds.json`: Search-indexing overrides.
- `work/`: <ID>/BRIEF.md a fresh owner starts from; README.md orders them and names the risks.
- `runs/`: <run>/: one run's brief, scripts, evidence and outputs; anything dated or made by one commission.
- `operator-experiments/`: <scenario>-<subject>-<date>/: design experiments the operator asked for, with his words, artifacts and limits.
- `knowledge/`: What was learned, by subject; claims marked observed (linked), inferred, proposed or unknown.
- `feedback/`: <slug>.md: an operator concern verbatim, dated recurrences, a disposition (untriaged, investigating, addressed, verified, recurring, declined) and what verifies it.
- `skills/`: <name>/SKILL.md: a method the topic repeats.
- `programs/`: <name>.json with <name>.py: maintained automation.
- `inputs/`: Source material several runs read, with source and licence.
- `support/`: <work-id>/: repairs done for the topic's work.
- `background/`: Prior research brought in from elsewhere.
- `reviews/`: Earlier reviews and audits.
- `reporting/`: State behind the Hub's research-report card.
- `.deliverables/`: Registered output versions, written only by deliverable_records.py.
- `history/`: Superseded pages.
<!-- layout:topic:end -->

- **Runs.** Record purpose, result and evidence in `README.md` or `CHECKPOINT.md`. Reused scripts become programs; no loose scripts or caches.
- **Outputs.** Register operator-facing [deliverables](../../../../../tools/deliverable-records/README.md): what it proves, the line it serves, `partner_summary` only for income results the partner may see, `review_requested` only when his choice changes the next step. Otherwise a `Deliverables:` line in the unit's `README.md` (a packet's `BRIEF.md`) says why the files are intermediate.
- **Moving.** `research_hygiene.py move SRC DST` keeps links working. Never move a file a manifest names. Nothing is deleted; superseded pages go to `history/`.

## The research home

<!-- layout:home:start (generated) -->
Home entries: `README.md`, `ATTENTION.md`, `INBOX.md`, `feeds.json`, `topics/`, `cohorts/`, `reviews/`, `navigation/`, `work/`, `library/`, `programs/`, `migrations/`, `history/`, `decisions/`, `.legacy-paths/`.
<!-- layout:home:end -->
See JSON `home` and [FILE-CONTRACT.md](../../../docs/reference/FILE-CONTRACT.md). Inboxes, briefs, owner messages: [levels, decisions and inbox](operator-attention.md). Archive: [STORAGE.md](../../../../../docs/internal/research-experimentation/STORAGE.md).

## The hygiene check

`research_hygiene.py check [--topic T]` lists each difference and its fix. The steward runs `apply` (the safe repairs, logged) every 6 hours and routes the rest to `steward.py gaps` and topic inboxes.

<!-- layout:findings:start (generated) -->
Safe repairs: `dated-one-off`, `bytecode-cache`, `stale-index`, `empty-folder`. The rest need an owner's judgment.
<!-- layout:findings:end -->
