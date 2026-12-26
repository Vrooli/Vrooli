# Architecture — Book Studio

## Scenario Purpose

Record this scenario's actual system shape and durable architecture decisions. Describe the shared React-Vite pattern only where it affects this scenario. Read the scenario's [service declaration](../../.vrooli/service.json) before describing runtime behavior.

## Scenario Shape

Book Studio is a Go API gateway (`api/main.go`) over Python edition/review/proof-library workers (`api/src/book_studio/`) plus a React/Vite UI (`ui/src/`) and Go CLI (`cli/`). The UI has three sections, Concepts, Review and Bookshelf; Concepts and Review open one concept view that presents generated proofs, audit gates, covers, the page-by-page reader, feedback and scene provenance, and `/revisions` selects retained editions and saves anchored notes. See [UI architecture](UI-ARCHITECTURE.md).

### Proof library and storage shape

- `api/src/book_studio/proof_builder.py` owns the reusable proof build orchestration: package -> cover composition -> previews -> proof audit -> edition-store retention -> proof-library ingest -> catalog refresh. It writes only through the edition repository, bounded proofs store and configured package root.
- `api/src/book_studio/proofs.py` owns proof presentation records and preview assets, stored under the `proofs` `cache` class root via the Go API composition root (`paths.CacheDir`) and the `--proofs-dir` argument.
- `api/src/book_studio/snapshot.py` builds deterministic `book-studio.production-snapshot.v1` records from retained edition evidence, including legacy flow-path `engine-manifest.json`, `customization.json`, `page-map.json`, `trim.json`, figures/fonts and fixed-layout handoff classification; it reads persisted `guidance.json` first (falling back to exact source-hash-matched engine build configs, never inventing historical provenance), resolves default launchpad guidance by template, records ambition/skills/deviations and binds skill guidance to `SKILL.md` digests. `api/src/book_studio/quality.py` owns the durable quality ledger with in-process snapshot/finding caches: structured findings with facets/root causes/history, config-driven propagation candidates, cross-edition risk checks, shared-cause/owner queues, snapshot comparison, fix verification, trust summaries joining audit evidence with calibrated operator/critic ratings, idempotent verdict ingestion from exact deliverable verdicts/review manifests, offline review import, and the read-only catalog quality summary used by `library.py`. Propagation rules, shared-entity prefixes, facet inference, guidance defaults, trust policy and check policy are data in `config/quality.json`, not code branches. Both live under the `quality` `data` class root (`paths.DataDir/quality`).
- `api/src/book_studio/releases.py` composes catalog readiness, operator approval and the read-only quality check: release preparation refuses while an open blocker affects the edition (own or shared) and the release packet/brief records the quality check evidence.
- `api/src/book_studio/deliverables.py` derives factual owner `.deliverables` manifests for retained proof/interactive editions through `tools/deliverable-records`; the proof and interactive builders register automatically and `sync` backfills idempotently. The portfolio weekly report reads these records, while the research topic links to them without duplicating ownership.
- Immutable editions, package assets, cover wraps/receipts, audit/provenance and proof docs live under the `editions` `data` class root (`paths.DataDir/editions`).
- `.vrooli/service.json` declares `storage.entries` for `editions`, `proofs`, `quality`, `renderer_config`, `toolchain`, `deployment` and `retention_receipts`; `storage-manager validate scenario book-studio` passes.
- `/api/proofs`, `/api/proofs/{proof}` and `/api/proofs/{proof}/asset/{asset...}` are local read-only endpoints with no sign-in gate (matching Video Studio); proof presentation data is regenerable from the retained edition store.
- `/api/quality/*` exposes the quality vocabulary/config, snapshots, per-edition risk checks, shared causes, snapshot compare, fix verification, findings (read/write), finding updates (including confirmed `linked_editions`), propagation, trust summary and snapshot sync. The local API mounts no auth middleware or session endpoint; write actors are recorded as `local`. If the scenario is ever exposed beyond the local host, add authentication at the service boundary deliberately. The React `/review` route groups retained editions into **book concepts** sorted with review-ready proof/audited concepts first and legacy flow concepts in a collapsed section; each concept card shows its featured proof cover and rating/flag badges, and the detail has a version rail (other/legacy/publisher copies collapsed), Read & art / Production / Review tabs, and a separate Quality ledger view for flags/causes/trust, with All book concepts / Awaiting review / Needs attention scopes; it defaults to the featured proof edition rather than the oldest stored row and presents the selected edition with a quality-check panel (own/shared risks and warnings), a cover-first whole-book reader with page controls (`GET /api/editions/{id}/proof/whole-book`; derived by prepending the first retained cover wrap when no retained `whole-book.pdf` exists), a production supply-chain panel (styles/routes/models/seeds/form-axis sources/timeline/notes), structured finding form, propagation candidates with confirmation linking, an investigation-flags queue, fix-verification evidence, a shared-causes/owner panel and a trust panel explaining rating evidence.
- `api/src/book_studio/review.py` also serves `whole-book` downloads in addition to PDF/EPUB/publisher artifacts; `api/src/book_studio/snapshot.py` includes `book_key` and `review_requested` in summaries and `api/src/book_studio/quality.py` marks catalog-latest editions in the snapshot index and reports auto-flag counts on created findings. `proof_builder` and `interactive_builder` register the `.deliverables` record before capturing the production snapshot so `review_requested` is recorded on the exact edition; `engine/checks/composition.py` samples the unfiltered raster with a dilated text-ink mask for text-on-art contrast, avoiding false failures on large display/early-reader type. Offline `api/tools/build_deliverables_review.py` HTML output is a legacy export helper; the project-owned review surface is the Review section (`/review`).

## System Boundaries



## System Boundaries

Record product-owned code, shared packages, and external dependency boundaries for this scenario.

## Contracts And Data Flow

Describe scenario-specific data and request paths. Link exceptions or alternate contracts to their implementation.

## Shared Infrastructure

List shared infrastructure this scenario uses and its boundary. Keep product behavior with its domain owner.

## Extension Rules

Describe where future changes should land. Keep capability, workflow, and persistence ownership in `DOMAINS.md`, `FLOWS.md`, and `DATA.md`.

## Architecture Maturity

State maturity only with current local code, tests, or operating evidence; replace starter claims as the implementation changes.

## Intentional Deviations

Record durable deviations from the shared guide, with a reason and revisit trigger.

## Documentation Architecture

Keep one local source for each concern and link details rather than copying inventories.

## Cross-References

- [Scenario integrations](INTEGRATIONS.md)
- [Scenario data](DATA.md)
