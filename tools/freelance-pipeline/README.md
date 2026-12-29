# Freelance opportunity pipeline

An operational intake, screening and capability-gap pipeline for the freelance line.
It exists to update opportunities itself and turn repeated near-misses into capability
investment signals — individual routine screens are not operator review items.

## What it does

- deduplicates observations by native listing id and preserves first/last seen plus source receipts;
- applies the hard gates before a listing can become an unsent proposal: original publication ≤ 48 hours old, source recheck ≤ 60 minutes old, stated or funded compensation evidence, direct scope fit, category proven, current work still unsatisfied, and permitted route;
- never sends, contacts, buys or submits anything; a qualified listing is only `prepare_unsent_proposal` for a separate approved action path;
- records every pass reason and groups capability gaps by category so the next capability investment is ranked by real demand, not by an operator queue;
- writes queryable state and a short progress report that focus on pipeline capability progress.

Only a category marked `proven` may qualify a listing. A listing in a `building`,
`waiting-operator`, `thin` or `proposed` category is recorded as `capability_gap` so it
feeds the category roadmap instead of becoming an operator decision.

## Use

```sh
python3 tools/freelance-pipeline/pipeline.py ingest \
  --input data/listings.json \
  --state-dir ~/.vrooli/research/topics/freelance-workflow-readiness/pipeline \
  --now 2026-12-15T18:00:00Z

python3 tools/freelance-pipeline/pipeline.py report --state-dir ~/.vrooli/research/topics/freelance-workflow-readiness/pipeline
python3 tools/freelance-pipeline/pipeline.py query --state-dir ~/.vrooli/research/topics/freelance-workflow-readiness/pipeline --category K3
```

Input is a JSON list or an object with `items`:

```json
{
  "id": "fl-40860359",
  "title": "Fix WordPress registration page",
  "url": "https://example.invalid/job/1",
  "category": "K3",
  "published_at": "2026-12-15T17:30:00Z",
  "observed_at": "2026-12-15T18:00:00Z",
  "source_checked_at": "2026-12-15T17:55:00Z",
  "status": "open",
  "work_remains": true,
  "route_permitted": true,
  "funding": {"evidence": "escrow_funded", "amount": 200, "currency": "USD", "source_url": "https://example.invalid/job/1"}
}
```

Funding evidence `escrow_funded`, `funded_milestone`, or `stated_payout_terms` with a
source URL is accepted; `payment_method_verified`, `paid_on_delivery` and `unknown`
are pass reasons, not funded work. All timestamps are timezone-qualified ISO 8601.

Run `python3 -m pytest tools/freelance-pipeline/test_pipeline.py`.
