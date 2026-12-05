# Observability — Source Ledger

The shared runtime, logging, and validation contract is in the [scenario observability guide](../../../../docs/architecture/scenario-observability.md). Read this scenario's [service declaration](../../.vrooli/service.json) before recording a health signal.

Add only scenario-specific signals with an owner source and a useful threshold; include the operator action or decision they support.

## Local operations

- [`RUNBOOK.md`](RUNBOOK.md) — operational procedures
- [`DEPLOYMENT.md`](DEPLOYMENT.md) — deployment readiness
- [`../business/MONETIZATION.md`](../business/MONETIZATION.md) — product and business signals
- [`../internal/PERFORMANCE.md`](../internal/PERFORMANCE.md) — performance measurements

## Journal enrichment status

Run `source-ledger policy show --scope <scope>` to read that corpus's
pending embedding and classification counts, deferred counts, and oldest
pending entry timestamp. The same fields are available in the scoped
`GetPolicy` response. Counts cover eligible evidence. Work withheld by
source quarantine remains queued and becomes eligible again when the
quarantine is lifted.

Each append commits the immutable observation, its text view, and its
pending inference work together. Without an explicit facet or a matching
local rule the original entry records `unclassified`. The eventual
classification is recorded as a facet assignment and used by recall and
compaction. Embeddings and classifications are supplied by a worker
that rotates between registered corpora. Failed jobs have durable retry
backoff from 15 seconds to four minutes.
