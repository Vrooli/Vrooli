# The topic folder

The standard for a research topic and the research home. Its data is [topic-layout.json](topic-layout.json); [`research_hygiene.py`](../scripts/research_hygiene.py) checks it and renders the lists here.

## What goes where

Only `README.md` and `MISSION.md` are required; an empty file is clutter. The manager keeps the rest; a new top-level page belongs in `knowledge/`.

<!-- layout:topic:start (generated) -->
- `README.md`: Where the topic stands and the next proof; one screen.
- `MISSION.md`: The operator's words verbatim, end state, scorecard, workstreams (mission.md).
- `CURRENT.md`: Live state when README.md cannot hold it.
- `INBOX.md`: Messages for an agent that is not running; only through scripts/inbox.py.
- `DECISIONS.md`: Open operator decisions, each with its work/<ID>/ packet; answered ones move to history/.
- `LEDGER.md`: Dated receipts, newest first.
- `TOOLS.md`: Capabilities whose failure changes the work, each with a Fallback:.
- `OPERATOR-WORDS.md`: Longer verbatim operator quotations; private to search.
- `REVIEW.md`: The latest research review.
- `REVIEW.html`: Its visual companion.
- `feeds.json`: Search-indexing overrides.
- `work/`: <ID>/BRIEF.md a fresh owner starts from; README.md orders them (planned, active, waiting, landed) with the risks.
- `runs/`: <run>/: one run's brief, entry page, scripts, evidence and outputs; anything dated or made by one commission.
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

- **Runs.** A run's `README.md` or `CHECKPOINT.md` says what it was, the result and the evidence. Reused scripts become programs; no top-level scripts or caches.
- **Outputs.** An output worth the operator's attention is registered with the [deliverable records tool](../../../../../tools/deliverable-records/README.md), saying what it proves and the line it serves; `partner_summary` only for income results the partner may see; `review_requested` only when the operator's choice changes the next step. Otherwise the unit's `README.md` (a packet's `BRIEF.md`) has a `Deliverables:` line saying why the files are intermediate.
- **Moving.** `research_hygiene.py move SRC DST` keeps links working. Never move a file a manifest names. Nothing is deleted; superseded pages go to `history/`.

## The research home

<!-- layout:home:start (generated) -->
Home entries: `README.md`, `ATTENTION.md`, `INBOX.md`, `feeds.json`, `topics/`, `cohorts/`, `reviews/`, `navigation/`, `work/`, `programs/`, `migrations/`, `history/`, `decisions/`, `.legacy-paths/`.
<!-- layout:home:end -->
What each holds: the JSON's `home`. Writers: [FILE-CONTRACT.md](../../../docs/reference/FILE-CONTRACT.md). Inboxes, briefs, owner messages: [levels](../../../../../docs/agent-system/LEVELS.md). Archive: [STORAGE.md](../../../../../docs/internal/research-experimentation/STORAGE.md).

## The hygiene check

`research_hygiene.py check [--topic T]` lists each difference and its fix; `apply` makes the safe repairs, logged. The steward runs `apply` every 6 hours and routes the rest to `steward.py gaps` and each topic's `INBOX.md`.

<!-- layout:findings:start (generated) -->
Safe repairs: `dated-one-off`, `bytecode-cache`, `stale-index`, `empty-folder`. The rest need an owner's judgment.
<!-- layout:findings:end -->
