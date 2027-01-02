# Data — Book Studio

This document is the canonical data ownership and storage map for the
scenario. Update it when domains add tables, files, blobs, external
records, retention rules, migrations, imports, or exports.


Use this document to answer:

- What data does the scenario persist?
- Which domain owns each data shape?
- Where is the source of truth?
- What is the retention/deletion story?
- How are schema changes handled?

## Storage Overview

The template default is embedded SQLite through `modernc.org/sqlite`.
The database path is resolved from the scenario id by `api-core/storage`, and
the API applies schemas on startup through `api-core/database`.

External storage resources should be introduced only when a real
domain needs them. Document those decisions in
[`INTEGRATIONS.md`](INTEGRATIONS.md) before editing
`.vrooli/service.json`.

## Data Ownership

Each domain owns its own tables and is the source of truth for its data.
The `health` domain owns no product data — it only probes configured
database reachability. As you build real domains, add a row per data
shape they persist: name it, name the owning domain, the storage backend,
the schema file that is the source of truth, the retention rule, and any
remarks. Keep blob/opaque bytes outside proto payloads, behind a seam
such as BlobStore.

| Data | Owning Domain | Storage | Source Of Truth | Retention | Notes |
|---|---|---|---|---|---|
| _(your data)_ | _(owning domain)_ | SQLite (default) | `api/internal/<domain>/schema.sql` | Product-defined delete trigger. | Per-domain ownership. |
| Retained book editions and immutable proofs (complete package + assets + covers + audit/provenance metadata) | library / edition review | `data` storage class, subpath `editions` (`~/.vrooli/data/vrooli/book-studio/editions/<sha256>/`) | `.edition.json` manifest hash | Retained until operator delete; exact bytes verified on read | Includes `interior.pdf`, `interior.epub`, source/customization/page maps, package assets, cover wraps/receipts, audit/provenance, recorded build guidance (`guidance.json` when built with explicit posture) and `BOOK-PROOF.md`. |
| Proof-library presentation records and web previews | proof library | `cache` storage class, subpath `proofs` (`~/.vrooli/cache/vrooli/book-studio/proofs/`) | `<edition_id>/proof.json` + `index.json` | Regenerable, bounded 8GiB; regenerated from retained edition bundles by `book_studio.proofs ingest` | Owned by `api/src/book_studio/proofs.py`; served at `/api/proofs` and `/api/proofs/{id}/asset/...` for the `/proofs` app view. |
| Production snapshots, structured review findings, propagation, flags and review imports | quality ledger | `data` storage class, subpath `quality` (`~/.vrooli/data/vrooli/book-studio/quality`) | `snapshots/<edition_id>.json`, `findings/<finding_id>.json`, `flags/<flag_id>.json`, `imports/<export_sha>.json`, `attachments/<attachment_id>/{content,meta.json}` | Durable operator evidence; bounded 1GiB; snapshots rebuild deterministically from retained editions; findings carry confirmed `linked_editions` and history; attachments no finding refers to are removed by `quality sync` after `attachments.orphan_retention_days` (7) | Owned by `api/src/book_studio/snapshot.py` + `quality.py`; served at `/api/quality/*` for the `/review` view and `book-studio quality` CLI. Imports include exact deliverable/review verdicts mapped to retained editions (source hash preserved on findings), `book-review-feedback/v1` exports and auto-created investigation flags from high findings or revise/reject decisions. Vocabulary, propagation rules, auto-flag decision policy, guidance defaults, trust policy and check policy live in `config/quality.json`; the library catalog supplies latest-edition markers and derived quality summaries, releases compose the quality check as a gate, and the proof index joins catalog quality summaries for portfolio reporting. Whole-book review PDFs are derived on request (`proof/whole-book`) from retained covers/interior, never stored as a second source of truth. A finding is one feedback message ([feedback-api.md](../reference/feedback-api.md)) stored with `facets` (+ `facet` = first), `ratings` keyed by `overall` or a facet id (+ `rating` = overall), `marks` (cover/spread/page/asset with an optional region box or point pin as image fractions; + derived `scope`) and `attachments` (records of uploaded files). Findings written before these fields read back in the same form without a migration (`facet` → `facets`, `rating` → `ratings.overall`, a non-edition `scope` → one mark). Flags store `finding_facets`. Attachment bytes live in `attachments/<id>/content` with `meta.json` (`book-studio.quality-attachment.v1`: edition, safe name, sniffed media type, size, SHA-256). |
| Preferred covers, completed books, lifecycle, listings and analytics sources | portfolio | `data` storage class, subpath `portfolio` (`~/.vrooli/data/vrooli/book-studio/portfolio`) | `concepts/<key>.json` (`book-studio.portfolio-concept.v1`), `books/<key>.json` (`book-studio.portfolio-book.v1`) | Durable operator decisions; bounded 256MiB; reopening keeps the book record (lifecycle `withdrawn`) with history | Owned by `api/src/book_studio/portfolio.py`; served at `/api/concepts` and `/api/books` and the `concepts`/`books` CLI. Concepts are projected from the quality snapshot index, findings, flags and proof index, never stored. A book's active `approvals[]` are read by `library.build_catalog` as exact-edition operator approvals, so release readiness and `releases.prepare` count them. Book events are the release ledger's `events.jsonl`. Vocabulary is `config/portfolio.json`. |
| Library catalog and imported exact verdicts | library | Store `catalog.json` + `reviews/` | `book_studio.library` output | Regenerated from store + imported verdict manifest | `reviews/manifest.json` binds each copied verdict to its source path and SHA-256. |
| Exact deliverable records and operator verdicts | library / release | Store `.deliverables/` + `releases/` | `tools/deliverable-records` manifest and appended verdicts; `book_studio.deliverables` derives edition records; `book_studio.releases` output | Retained with edition store; release events append-only | `.deliverables` binds each retained edition to its exact files, a factual `weekly_outcome` and operator production-readiness verdict (`publish_as_is`); `book_studio.proof_builder` / `interactive_builder` register each new edition automatically and `python -m book_studio.deliverables sync` backfills/idempotently repairs missing records. `releases/<edition_id>/release.json` + `events.jsonl` track only approved editions. |
| Renderer config, local toolchain, retention receipts, deployment metadata | runtime setup/infrastructure | `data` class subpaths `renderer.json`, `toolchain/`, `deployment/`; `state` subpath `retention/` | Explicit storage entries in `.vrooli/service.json` | Non-regenerable except bounded toolchain; retention receipts rewritten by shared retention owner | Declared in scenario `storage.entries` so storage-manager validates zero findings. |
| Book-type templates and critic checks | shared package | `packages/book-interiors/` | `templates/*.json`, `critic-checks.jsonl`, generated `catalog/` | Repository-versioned | Runtime reads catalog; research library is provenance only. |

## Schema Map

Each domain's schema file lives beside the code that interprets it. The
`system schema` is the only cross-cutting, non-domain table set.

| Table/File/Object | Owner | Defined In | Used By |
|---|---|---|---|
| _(your domain tables)_ | _(owning domain)_ | `api/internal/<domain>/schema.sql` | That domain's repository/service/handlers |
| system schema | infrastructure | `api/internal/database/system.sql` | API boot and cross-cutting DB setup |
| proof library files | proof library | `api/src/book_studio/proofs.py` (`index.json`, `<edition_id>/proof.json`, `assets/`, `metadata/`) | Proof library API/CLI/UI |
| production snapshot and finding records | quality ledger | `api/src/book_studio/snapshot.py` (`book-studio.production-snapshot.v1`), `api/src/book_studio/quality.py` (`book-studio.quality-finding.v1`, `book-studio.quality-flag.v1`, `book-studio.quality-attachment.v1`, `book-studio.quality-trust.v1`) | Quality API/CLI/UI, builders, review imports |
| concept and book records | portfolio | `api/src/book_studio/portfolio.py` (`book-studio.portfolio-concept.v1`, `book-studio.portfolio-book.v1`), vocabulary `config/portfolio.json` | Concepts/books API, CLI and UI; library catalog (completion approvals); release ledger (event kinds) |
| deliverable manifests | library / portfolio evidence | `api/src/book_studio/deliverables.py` + shared `tools/deliverable-records/deliverable_records.py` | Proof/interactive builders, library catalog, portfolio weekly report |

<!-- EXAMPLE-DOMAIN:notes START -->
### Example domain — `notes` (removed by `template-manager detemplate`)

The template ships the `notes` domain as a worked CRUD slice with a
binary attachment-upload exception, showing how a real domain owns its
tables, metadata, and opaque blob bytes. Copy its shape, then remove it.

Its Data Ownership rows:

| Data | Owning Domain | Storage | Source Of Truth | Retention | Notes |
|---|---|---|---|---|---|
| Notes | notes | SQLite | `api/internal/notes/schema.sql` | Until deleted by future product behavior | Template reference data; remove with notes domain. |
| Attachment metadata | notes | SQLite | `api/internal/notes/schema.sql` | Until parent note or attachment is deleted by future product behavior | Metadata only; bytes are stored through BlobStore. |
| Attachment bytes | notes | Filesystem BlobStore by default | BlobStore implementation in notes handler module | Same lifecycle as metadata | Opaque bytes stay outside proto payloads. |

Its Schema Map row:

| Table/File/Object | Owner | Defined In | Used By |
|---|---|---|---|
| notes tables | notes | `api/internal/notes/schema.sql` | notes repository/service/handlers |

Its Retention And Deletion row:

| Data | Delete Trigger | Retention Rule | Current Gap |
|---|---|---|---|
| Template notes data | Domain removal or future product delete behavior | Local development data only | Real scenarios must define product-specific deletion semantics. |
<!-- EXAMPLE-DOMAIN:notes END -->

## Migrations And Compatibility

The generated template uses idempotent schema bootstrap. Domain schema
files should use `CREATE TABLE IF NOT EXISTS` and live beside the code
that interprets them.

For production data migrations that need column drops, renames, or data
backfills, add a scenario-specific migration plan here and update
[`../internal/DECISIONS.md`](../internal/DECISIONS.md) with the tradeoff.

## Import / Export

| Path | Format | Owner | Status |
|---|---|---|---|
| None yet. | n/a | n/a | Add when product requirements include import/export. |

## Retention And Deletion

| Data | Delete Trigger | Retention Rule | Current Gap |
|---|---|---|---|
| _(your data)_ | What removes it. | How long it is kept. | Real scenarios must define product-specific deletion semantics. |

## Privacy Notes

Generated template data is local development data. If a scenario stores
personal, regulated, customer, financial, or sensitive business data,
update this document and [`../internal/SECURITY.md`](../internal/SECURITY.md)
before implementation expands.

## Cross-References

- [`DOMAINS.md`](DOMAINS.md) — data ownership by domain
- [`INTEGRATIONS.md`](INTEGRATIONS.md) — external resources and scenarios
- [`../reference/configuration.md`](../reference/configuration.md) — runtime configuration
- [`../internal/SECURITY.md`](../internal/SECURITY.md) — privacy/security posture
