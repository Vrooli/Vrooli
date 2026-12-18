# Performance — Source Ledger

This document records performance budgets, current measurements, known
constraints, and regression procedures.


Use this document to answer:

- What performance matters for this scenario?
- What budgets or thresholds apply?
- How are measurements captured?
- What performance risks remain?

## Budgets

| Surface | Budget | Measurement | Status |
|---|---|---|---|
| UI build | 5-10 minutes accepted for current Vite module graph | lifecycle/test-genie build logs | inherited |
| API health | responsive under lifecycle health timeout | `/health` check | active |
| UI health | responsive under lifecycle health timeout | `/health` check | active |
| Wake per-entry excerpt | first of line or character ceiling | wake response counters | active |
| Wake whole view | first of line or character ceiling | `lines_used`, `chars_used` | active |

## Current Measurements

| Measurement | Value | Source | Date |
|---|---|---|---|
| Warm recall p95 (5 sequential runs) | 1.16 s | `vrooli-memory recall recall "durable shared memory and scope" --scope agent-memory --limit 5 --json`; steady samples 1.12–1.16 s after a 1.87 s cold sample | 2026-08-07 |
| Warm wake p95 (5 sequential runs) | 0.93 s | `vrooli-memory wake --scope agent-memory --budget 120 --json`; samples 0.85–0.93 s | 2026-08-07 |
| Direct source-ledger recall p95, agent-memory | 0.21 s | Five managed Connect requests after phase 19; samples 0.19–0.24 s | 2026-08-08 |
| Direct source-ledger recall p95, team:marketing-crew | 0.09 s | Five managed Connect requests over 305 imported entries | 2026-08-08 |
| Direct source-ledger recall p95, phase10-validation-20260806 | 0.08 s | Five managed Connect requests | 2026-08-08 |
| Direct source-ledger wake p95, agent-memory | 0.06 s | Managed Connect request with 256-line budget | 2026-08-08 |
| vrooli-memory client recall p95, agent-memory | 1.31 s | Five `vrooli-memory recall` requests; samples 1.21–1.31 s after source-ledger cutover | 2026-08-08 |

### Federation budget investigation — 2026-11-04

Search Hub's 7-day `source-ledger.scopes` provider telemetry recorded 2,204
routed calls, 1,941 degraded calls (88.1%), 1,142 timeout reasons, and 4,007
ms provider p95. Source Ledger's scenario health was green during the check.
One end-to-end `vrooli-memory recall` command took 5.134 seconds. A retained
fixed-query-embedding benchmark measured 1.638 seconds p95 for SQL/vector
recall at 22,509 nodes. The latter excludes live query embedding and is not a
like-for-like measurement, so it cannot identify which segment dominates the
current provider timeout.

The request currently permits embedding execution for up to 15 seconds, while
Search Hub's configured provider leg budget is four seconds. This is a
cross-scenario deadline mismatch, not proof that embedding alone causes the
timeout. The recall queries now restrict latest-assignment work to the active
scope and add indexes for latest-assignment lookup, mark lookup, and scoped
time ordering. The owner build and lifecycle restart completed healthy on
2026-11-04 (build identity
`sha256:eec7ed5d39d6f9ed449b1e27089e2f8b001c09c1ea77a8923b3f9b3fa6325738`).
No post-change recall timing or SQL plan was captured, so no latency
improvement is claimed. The next useful measurement separates embedding,
candidate loading, vector scoring, and serialization under the same query and
corpus conditions, then compares provider p95 against the four-second budget.

### Three-times corpus measurement

**2026-10-28 qualification:** The earlier benchmark copied only the main
SQLite file, so committed data in an active WAL could be omitted; the WAL
state at the time of the 2026-08-08 measurement is unknown. The historical
numbers below are retained, but do not establish a complete live-corpus
baseline. The benchmark now takes a consistent SQLite snapshot including WAL
data and uses that same snapshot for both comparisons. A current scale-one
screen and its limits are retained in the research cohort's
`evidence/search-and-usage/recall-wal-snapshot-benchmark.json`.

The disposable Go benchmark `api/cmd/measure-recall` copies the live database,
retains the 1,294-entry compaction canopy, and adds packed-blob synthetic
entries until the measured scope is exactly three times its current size. It
never writes the authority. On 2026-08-08, `agent-memory` measured 3,507
entries and 1,294 summaries at baseline, then 10,521 entries and 1,294
summaries at three times size. Direct recall p95 was 0.188 s at baseline and
0.377 s at three times size, both inside the 1.50 s post-extraction ceiling;
the fixed fixture returned the same top entry ID
`0005522f-b40d-4cde-b1b6-d9a671cfd590`. No SQL prefilter or ANN index was
needed. The measurement uses the same packed vector representation as the
live corpus, so JSON decoding overhead is not hidden in the fixture.

These are the pre-extraction baselines against the live managed `vrooli-memory`
scenario after the compaction canopy was restored. They are not fixture or
empty-forest measurements.

## Post-Extraction Ceilings

| Surface | Ceiling | Rationale |
|---|---:|---|
| Warm wake p95 | 1.20 s | Allows a bounded cached discovery/network hop over the 0.93 s baseline. |
| Warm recall p95 | 1.50 s | Allows a bounded cached discovery/network hop over the 1.16 s baseline. |

### November 27 Memory cutover follow-up

The live agent-memory corpus had about 28,600 entries and forest nodes
combined. Full topic recall still evaluates all visible nodes. It overlaps the
embedding request, vector read, and text projection. A single bounded vector
snapshot uses database versions to invalidate on enrichment, source changes,
or a generation switch. Pure category lists use indexed entry IDs and current
accounts without reading canopy text or embeddings.

Two immediate repeats per selected query measured 1.43–1.46 s through the
direct Memory API, 82 ms for a category-only list, and 10 ms for known-ID zoom.
A first-touch Memory CLI topic query took 5.02 s after the ledger restart.
The warm sample is descriptive. Across nine explicit Search Hub calls the
Memory provider took 1.51–1.96 s, above its 1.50 s p95 target. Client startup
and provider routing are measured separately. Default routing still requires
an independently reviewed provider suite and a passing evaluation.

On a disposable snapshot, five fixed-embedding requests measured a 1.16 s
sample p95 at 28,633 nodes and 2.17 s at 66,159 nodes after tripling the
journal entries. Both runs returned the same first result with zero lexical
fallbacks. The benchmark omits gateway and client work. At that larger corpus
size, the exact scan alone exceeds the provider target.

### Follow-up stage measurements

Recall now reports `Server-Timing` with total, projection, dense wait,
ranking, and usage durations. Dense wait measures the time spent after the
text projection finishes. The embedding and vector reads can overlap with
the projection. Both caches retain up to two scopes within their byte limits.
Scoped text revisions advance with journal, case metadata, policy, pin, and
forest changes. Crossing a pin review date also invalidates the text cache.
Foreground embedding has an 1,100 ms budget. An open-case query with no open
accounts still checks matching text for unverified observations.

A warm mixed-scope live probe measured a 411 ms sample p95 for 16 direct
Source Ledger calls, 441 ms for 12 direct calls at concurrency four, and
376 ms for 12 explicit Search Hub provider calls. The same probe measured
373 ms through the direct Memory API. These samples contain closed, scoped,
open, and unrelated prompts. The probe does not establish sustained, cold,
or growth-scale service percentiles.

### Journal availability and lexical recall under inference failure

Run from `scenarios/source-ledger`:

```sh
SOURCE_LEDGER_PERF_ENTRIES=5000 go -C api test -run '^TestLocalOutagePerformance$' -count=1 -v .
SOURCE_LEDGER_PERF_ENTRIES=29000 go -C api test -run '^TestLocalOutagePerformance$' -count=1 -v .
go -C api test -run '^TestAppendAndFindNewEvidenceWhileCompactionWaitsForProvider$' -count=1 .
```

The fixture uses a disposable file-backed SQLite journal and 21 distinct
captures. A fake inference provider fails each request after 8 ms. The
first query after each append has an invalidated text projection. The
second query reuses the warm projection. Both must return the new entry
first. SQLite filesystem caches are warm from loading the fixture.

| Fixture | Append p50 / p95 | Invalidated recall p50 / p95 | Warm recall p50 / p95 | Append through recall p50 / p95 |
|---|---:|---:|---:|---:|
| 5,000 entries, old synchronous append and lexical scoring | 17.29 / 19.65 ms | 67.93 / 83.25 ms | 23.13 / 27.36 ms | 85.03 / 102.53 ms |
| 5,000 entries, background enrichment | 0.58 / 0.67 ms | 41.28 / 42.84 ms | 10.31 / 10.85 ms | 41.82 / 43.36 ms |
| 29,000 entries, background enrichment | 0.60 / 9.22 ms | 231.33 / 248.72 ms | 24.73 / 26.79 ms | 234.10 / 253.77 ms |

The baseline uses the append method from `fcee2c0fc1a` and the prior
lexical loop through a temporary Go overlay on the same fixture and
machine. This measures the service paths. Live network, provider, and
full-corpus ranking latencies vary. The separate compaction test holds
the summarizer in flight and requires an append and first lexical recall
within a two-second request deadline.

## Context ceilings

The default bounded-view policy is 96 lines / 12,000 characters for the whole
wake and 2 lines / 200 characters for each entry. Both ceilings are enforced
at excerpt time and again at admission time. The first reached unit governs;
the response records both counters and the number refused. Pins are ordered
first but are subject to the same whole-view backstop.

The character ceiling is necessary because journal entries are commonly
single-line JSON: line counting alone would treat a 5,000-character entry as
one line and would not bound prompt cost.

The ceiling is a regression gate, not a promise that the first cold request is
warm. Cold-start and provider enrichment timings remain separately observable.

## Known Constraints

- Vite production builds may process the generated module graph and take
  several minutes.
- Performance budgets for real product workflows must be defined after
  domains and UX flows are known.

## Regression Procedure

1. Run the server-owned comprehensive suite and record its run id.
2. Capture relevant API/UI command timing.
3. For UI interaction regressions, use `ui/perf/README.md` and the
   provided capture template.
4. Record persistent findings in this document or
   [`PROBLEMS.md`](PROBLEMS.md) depending on whether they are accepted
   constraints or unresolved debt.

## Cross-References

- [`../operations/OBSERVABILITY.md`](../operations/OBSERVABILITY.md) — signals and telemetry
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — release checklist
- [`TESTING.md`](TESTING.md) — coverage and test expectations
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved performance debt

On 2026-11-30 the isolated binary queried a read-only backup of the existing
26,476-entry ledger with its inference peer unavailable. Nine of the 12
reviewed positive cases in `source-ledger.scopes.primary` returned an expected
entry within their declared top-k. Every response reported
`SEMANTIC_UNAVAILABLE`. This measures lexical fallback coverage on the reviewed
positives. The fixture does not establish semantic retrieval quality or whether
a model's generated claim is entailed by its cited inputs.

A separate local `qwen3.5:4b` evaluation used four held-out synthetic pairs.
All four outputs passed the citation format checks, all eight scored fact
anchors appeared under their expected source IDs, and the downstream model
answered all four short questions correctly. Manual review found an extra
incorrect qualification in one accepted summary. It attributed “untouched”
to the west collector when the source applied it to the east collector. The
citation validator checks source identity and coverage. Original evidence
remains available for checking entailment.

To rerun the model sample with an already installed local Ollama model:

```bash
SOURCE_LEDGER_LOCAL_MODEL_EVAL=qwen3.5:4b go -C api test ./internal/forest \
  -run TestLocalModelSummaryAndAnswerEvaluation -count=1 -v
```
