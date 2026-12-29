# Data — Prose Studio

## Manuscripts and recovery

Locate a piece, its original run, its immutable versions and the records that must survive a restore. See [desk operations](../operations/DESK.md) for the upgrade rehearsal.

## Storage Overview

The desk uses embedded SQLite through `modernc.org/sqlite`.
The database path is resolved from the scenario id by `api-core/storage`, and
the API applies schemas on startup through `api-core/database`.

External storage resources should be introduced only when a real
domain needs them. Document those decisions in
[`INTEGRATIONS.md`](INTEGRATIONS.md) before editing
`.vrooli/service.json`.

## Data Ownership

The desk schema in `api/internal/prose/desk_schema.go` holds projects, pieces, notes and revision history. The origin projection in `desk_projection.go` links legacy work by identity. Independent drafts with matching titles stay separate. The recovery code in `desk_backup.go` handles private library copies. A library export is distinct from an installation backup and a clean manuscript export.

Training sets and their permissions belong to `api/internal/models`. Preserve the original source, review state and owner job references separately from the writing project. Restoring manuscripts cannot authorize use of someone’s samples.

**One rule dominates this scenario's data model: for a consumer-declared record,
the file is the source of truth and the row is a projection.** The row carries
`authority: file`, checked on every write path. An API write to it is refused
naming the file. Its version is the content hash of the file, not a counter.
Deleting the file marks the record `unregistered` rather than deleting it, so a
candidate generated six months ago still resolves its provenance. There is no
round-trip sync, and promotion from operator-authored to declared is one-way.

The second rule: **the convergence graph is append-only.** No round, candidate,
or selection event is ever mutated. Rerolling adds; rejecting adds; committing
adds. This is what makes "what did we not choose, and what did it measure?"
answerable later, and it is why cost attributes across a whole set rather than
to the survivor.

## Schema Map

| Data | Owning implementation | Lifecycle |
|---|---|---|
| Working text, projects, versions, notes, import origins, operation and return receipts | `api/internal/prose/desk_schema.go` | The working generation advances conditionally. Versions preserve earlier text. |
| Revision proposals and decisions | `api/internal/prose/editorial.go` | Each request retains its original base. |
| Situations, runs, ratings, records, sessions, rounds, candidates, selections, documents, sections and declarations | `api/internal/prose/schema.go` | Old runs and their selected versions remain available after projection. |
| Openings, facts, résumés and cover letters | `api/internal/jobs/schema.go` | A draft references the opening and evidence used to prepare it. |
| Corpora, samples, collection pages, import batches, snapshots, jobs and readings | `api/internal/models/catalog.go` | Changes advance a set revision. Jobs retain references to their reviewed inputs. |
| Private voices and piece bindings | `api/internal/models/serving.go` | A promotion receipt identifies the candidate. Bindings can be removed or rolled back. |

## Migrations And Compatibility

Startup applies additive schema changes. Rehearse a backfill and verify source hashes on an isolated copy before upgrading existing work. Follow [desk recovery](../operations/DESK.md) to verify rollback. A portable library file cannot replace that checkpoint.

## Import / Export

[Import](../guides/studio-v5.md) creates editable text after extraction review. Clean export carries reader-facing text. [Library backup](../guides/settings.md) preserves private material and restores independent copies. [Training](../guides/training.md) imports sample data after preview.

## Retention And Deletion

Archiving keeps projects recoverable. Restoring an earlier revision preserves later history. Withdrawing a sample restricts its use. Do not assume that withdrawal removes downloaded copies or completed model artifacts. Check the job owner separately.

## Privacy Notes

Treat the database and backup as private writing. Keep personal documents, notes and sample text out of telemetry. Recheck permissions before enabling restored material.

## Cross-References

- [`DOMAINS.md`](DOMAINS.md) — data ownership by domain
- [`INTEGRATIONS.md`](INTEGRATIONS.md) — external resources and scenarios
- [`../reference/configuration.md`](../reference/configuration.md) — runtime configuration
- [`../internal/SECURITY.md`](../internal/SECURITY.md) — privacy/security posture
