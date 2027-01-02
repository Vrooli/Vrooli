# Data — Source Ledger

## Authority

The SQLite journal is the one corpus authority. `entries` and its provenance
columns are append-only. A write either commits the complete source entry and
its journal high-water mark or commits nothing. Corrections append facet
assignments; they do not rewrite the entry body. The production authority is
`scenarios/source-ledger/data/source-ledger.db`; `vrooli-memory` retains only
the harness integration tables after the phase-15 cutover.

The database is non-regenerable and must be registered with
`data-backup-manager`. A restore is valid only when entry counts and per-row
body hashes match the live authority.

## Derived Data

The forest is a rebuildable cache. `summaries`, `tree_edges`, embeddings,
facet text, and recall statistics may be regenerated from journal rows and
policy data. Compaction never deletes a source entry. A provider outage may
pause enrichment, but it cannot make the journal unavailable for append or
projection consumers.

## Scope Model

Every corpus-bearing table carries `scope` or is joined through an owning
scope. `agent-memory` is the default only at the request boundary. A named
scope has its own vocabulary, retention policy, residency budget, wake budget,
and frontier target. Queries must filter scope before scoring or rendering.

## Migration Invariants

An append-only migration must preserve:

1. the union of entry IDs from both source sets;
2. each shared entry body hash;
3. dependent facet text, embedding, assignment, mark, and provenance rows;
4. the high-water mark and append-only triggers; and
5. the distinction between journal authority and rebuildable derived rows.

## Retention

Retention controls recall and compaction eligibility. It never authorizes
deletion of journal rows. Pins, reviews, and supersession are append-safe
state transitions over immutable source material.

## Architecture Maturity

The data contract distinguishes authoritative journal rows from rebuildable
forest state. Backup registration and migration evidence are deliberately
deferred to the corpus-authority phase.

## Contracts And Data Flow

Append requests write the journal authority first; derived forest and recall
state are downstream projections that can be rebuilt from authoritative data.


This document distinguishes durable source material from derived ledger state.

## Storage Overview

Source Ledger owns two SQLite files. The data-class `source-ledger.db`
holds the authoritative journal and its derived indexes. The cache-class
`files-index.db` holds FTS chunks and embeddings derived from the research
home. The manifest declares each file and both SQLite sidecars. The recall
benchmark reads a committed source snapshot and uses disposable copies
for synthetic entries.

The files cache records schema generation 2 in SQLite `user_version`.
Startup upgrades complete generation 0 and 1 caches in one transaction. Startup
and offline conversion verify the supported version, FTS5 table, stable
chunk row IDs and required columns. A missing FTS table alongside existing
file metadata requires a rebuild. Recreating only that table would make
unchanged files disappear from search. A future generation requires a
compatible reader or a separate clean cache. Never lower the version tag
to force compatibility. These checks verify layout. They do not detect
every form of data corruption.

Sync reports file changes after each batch commits. If storage runs out,
the read fails and the next sync retries from the last committed state.
After restoring a compatible cache, the first search reconciles current
files and policy before serving results. Keep the authoritative research
home and journal separate from cache recovery.

### Research embeddings

The cache uses a separate AI Go recipe for files. Its digest binds the
owner's pinned Nomic model and tokenizer, declared runtime build, precision,
task prefixes, excerpt rules, chunker version, dimensions and normalization.
Both query and document responses must match the typed AI Gateway receipt
for provider, model, artifact SHA-256, normalization and actual width.
The gateway exposes the artifact it verified. The runtime build remains
an owner declaration and cannot be independently checked in that receipt.

`file_vector_space` tracks the selected recipe and its generation. A
recipe switch advances the generation, so a delayed writer cannot publish
even after a switch back. The serving index, coverage and queue use
`vectors.recipe_id` for both embeddings and refusals. Legacy rows have no
recipe. They remain ineligible until a verified response replaces them.
There is at most one stored vector per content hash.

Upgrade AI Gateway before Source Ledger. A gateway without the digest
leaves new batches pending and queries lexical. Budget for re-embedding
eligible legacy chunks before rollout. For rollback use a compatible
reader or a separate rebuilt cache. Readers predating version checks
cannot safely consume the mixed cache.

One background queue groups eligible prose by content hash and gives
queried chunks priority. Inference runs outside the sync slot. A batch
rechecks that its hashes still have eligible indexed references before
inserting them in one transaction. A duplicate acknowledgement leaves
the first committed value intact. Only a successful commit updates the
in-memory search index. Removing the last indexed prose reference retires
the vector in the same transaction as the chunk change. Other visible
copies can continue using a shared vector.

Invalid batch counts, nonfinite values, incompatible dimensions and
failed writes leave work pending. A malformed stored vector encountered
during loading degrades search to lexical results. A recipe mismatch
ends the batch without per-text retries or refusal markers.

### SQLite maintenance

Both writers initialize incremental auto-vacuum before creating schema in a
new file. Every 15 minutes the owner runs a bounded maintenance pass on each
file, measuring the freelist and the database and WAL lengths. It returns free
pages above the shared threshold while keeping a reserve for reuse. SQLite
checkpoints the WAL, and the maintenance pass reports contention as a
deferral. Journal retention and compaction govern records separately.

The journal stores append positions as explicit integer keys. On the first
boot of an older database, one transaction copies each existing rowid to a
durable position, including gaps, and validates the original high-water
mark. Subsequent appends write the entry, position, and high-water mark
together. Cursor lookups and ties between entries with the same timestamp
use those positions. The migration preserves the entry table and its
relationships in place.

Legacy journal files keep their current auto-vacuum mode. The storage
maintenance pilot rehearses migration and a full VACUUM on an isolated
journal fixture. Any future conversion of the live journal requires an
owner-controlled stopped window and verification against a copy of that
database.

For an existing research index, use the owner conversion command from
`scenarios/source-ledger/api` after the lifecycle reports the live instance
stopped:

```bash
go run ./cmd/convert-files-index --apply
```

The command holds the lifecycle lock, verifies the known FTS schema and its
stable chunk IDs, and checks free space before rewriting. Its JSON receipt
reports the mode, file sizes, and any deferral. A second run verifies the
existing incremental mode and handles any pending checkpoint.

## Data Ownership

Journal owns source entries; forest, facets, recall, and federation own only
their derived or policy records.

## Schema Map

The schema map follows the ledger domains named in `DOMAINS.md`; generated
proto packages will become the wire-level schema source of truth.

## Migrations And Compatibility

Migration must preserve entry identity, body hashes, provenance, and append-only
guards before any consumer cutover. The one-shot copy of the engine-owned
tables from `vrooli-memory` ran on 2026-08-07 (PROGRESS.md, phase 15) and its
command was then retired; `harness_projections`, `harness_import_runs` and
`journal_retry_queue` stayed in `vrooli-memory`. The source-ledger database is
a non-regenerable `data-backup-manager` target.

## Import / Export

Import and export are bounded service operations and never authorize edits to
existing journal rows.

## Retention And Deletion

Retention affects recall and compaction eligibility; the journal has no delete
path.

## Privacy Notes

Source bodies and provenance remain inside the owning ledger database and are
not copied into consumer projections.

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md)
- [`DOMAINS.md`](DOMAINS.md)
- [`FLOWS.md`](FLOWS.md)

## Physical deletion design

Quarantine, withdrawal and membership revocation remove evidence from serving.
The journal and historical backups can still contain the original bytes.
Deployments with physical-erasure commitments need a separate payload store
before admitting such evidence into the immutable journal.

Use a per-corpus payload reference on a new write path. Put body text,
descriptive metadata that can itself be identifying, and evidence snippets
behind that reference. Keep only permissible audit identifiers, checksums and
policy decisions in the journal. Treat every summary, embedding, search
projection, model request, export and backup as a copy with its own retention
authority. A deletion transaction first denies release and schedules dependent
purges through the recorded lineage. Complete the deletion receipt only after
all owned copies have been erased or their isolated encryption keys destroyed.
Apply the same purge during backup recovery before serving restored data.
External recipients retain their downloaded copies according to publication
terms. Subscriber results therefore stay request-scoped by default.
