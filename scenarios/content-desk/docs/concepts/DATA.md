# Data — Content Desk

## Accepted Marketing I16 scope — 2026-10-04

Full owner approval Sentinel_7062584135208191865fc82f43a4ded8 at 20:54 UTC governs the added canonical PRD/requirements targets. See ../internal/goal/GOAL.md and its exact materials. The canonical target remains ahead of runtime; the rows below distinguish currently implemented domains from those still open and do not claim live qualification or activation.

Content Desk owns the full Today/Plan/Create/Review/Learn/Content experience, native structured formats, campaign-free project scope, exact source/revision/method/import/package state and safe recovery. Asset Studio is the media byte/candidate/release owner; Channel Manager owns timed release/actions/outcomes; Planner owns accepted human time. External writing remains first-class and generation optional. D-003 does not prohibit manual/external composition or qualified suggestions; D-013/D-018 hypothetical media ownership, D-015 blanket collaboration deferral and unchanged default-console expression are superseded at this bounded accepted scope. Campaign slots constrain actual campaign-attached drafts, not unrelated projects/collections. Per-variant approval never inherits. The append-only legacy importer does not implement article restore/update. Real provider collection remains qualified, while safe native/manual observations are mandatory.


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
| Campaign | campaigns | SQLite | `api/internal/campaigns/schema.sql` | Retained after close as historical record. | Theme, audiences, channels, hypotheses, linked SKUs, status, evidence refs. |
| Artifact slot | campaigns | SQLite | `api/internal/campaigns/schema.sql` | Follows its campaign. | Declared channel/format slots and their occupancy. The budget is a hard cap. |
| Draft | artifacts | SQLite | `api/internal/artifacts/schema.sql` | Retained; abandoned drafts are marked, not deleted. | Body, hook, type, lane, audience, channel, status, approval attribution. New drafts receive a project-ref row; `unassigned` is explicit. Legacy drafts without that row remain unmapped until reviewed. |
| Project | projects | SQLite | `api/internal/projects/schema.sql` | Retained as an active editorial scope. | UUID, unique non-empty name and active status; reserved id `unassigned` is not creatable. Drafts hold an artifacts-owned soft reference, validated against active projects at creation. |
| Revision | artifacts | SQLite | `api/internal/artifacts/schema.sql` | Follows its draft. | Prior bodies, so an edit history survives review. Records whether a revision came from the operator or a commissioned agent. |
| Image attachment | artifacts | SQLite | `api/internal/artifacts/schema.sql` | Follows its draft. | **Reference and metadata only, never bytes** (D-018): an `image-tools` asset id, resolved path, role (`banner` or `inline`), declared aspect ratio, alt text, and position. Bytes live in image-tools. |
| Claim | claims | SQLite | `api/internal/claims/schema.sql` | **Never deleted.** | Assertion text, kind, verification state, search date for novelty claims. Shared across drafts. |
| Evidence | claims | SQLite | `api/internal/claims/schema.sql` | Follows its claim. | Either a citation or a re-runnable check with command, expected result, last run, last observed result. |
| Citation | claims | SQLite | `api/internal/claims/schema.sql` | Follows the draft. | The many-to-many join between drafts and claims, carrying the **span of draft body the claim supports**. The anchor is P0 because it cannot be backfilled later — nobody can reconstruct which sentence an old citation was for. |
| Remediation | ledger | SQLite | `api/internal/ledger/schema.sql` | **Never deleted.** | The response to a contaminated publish record: kind (correct in place, publish a correction, retract, accept and annotate) and state. Closes the loop the contamination report opens. |
| Post type | posttypes | SQLite | `api/internal/posttypes/schema.sql` | Seeded at boot; reseed overwrites. | Medium, paired-skill ref, required fields, activation criteria, failure-mode set. |
| Review run | review | SQLite | `api/internal/review/schema.sql` | Retained as history. | Per-failure-mode verdicts with evidence, plus challenge and resolution state. |
| Publish record | ledger | SQLite | `api/internal/ledger/schema.sql` | **Never deleted.** | Draft, channel, URL, platform post id, series, prior post, published timestamp. The draft reference is **nullable by design** — see D-012. |
| Coverage snapshot | ledger | SQLite | `api/internal/ledger/schema.sql` | Rebuildable. | Derived from publish records; safe to drop and recompute. |
| Subject mention | ledger | SQLite | `api/internal/ledger/schema.sql` | Follows its publish record. | Which subjects a published post introduced, per audience. |
| Narrated item | ledger | SQLite | `api/internal/ledger/schema.sql` | Follows its publish record. | What a post said about a subject, so later posts advance rather than repeat. |
| Import key | ledger | SQLite | `api/internal/ledger/schema.sql` | Permanent. | Content-addressed hash with a unique index; the mechanism behind idempotent import. |
| Outreach registry (campaigns, leads, sequences, rules, sources, proof) | outreach | Tracked JSON files (`scenarios/content-desk/outreach/**`) + SQLite index | `outreach/campaigns`, `outreach/sequences`, `outreach/rules`, `outreach/sources`, `outreach/manifest.json` | Retained; SCRYR repo rows lead IDs only; private identity in `~/private/scryr/prospects/` | Reviewed registry wins for campaign/lead/sequence definitions; full map in [domain DATA](../domains/outreach/DATA.md). |
| Outreach operational state | outreach | SQLite (`outreach/outreach.db`) | `outreach/schema/schema-v4.sql` + `outreach_store._migrate` + `schema_migrations` | Retained; backup bundle in scenario data storage | Conversation phases, qualification evidence, reply drafts (no raw inbound body), suppressions, approvals/deliveries mirror, experiments, events/audit, outcomes. |
| Outreach backups | outreach | ZIP bundles under `scenarios/content-desk/data/outreach/backups/` (declared `data` storage) | `outreach.py backup create` manifest with SHA-256 per file + sqlite backup | Retained; excluded from private stores | Restore only to staging after verification; see [DATA](../domains/outreach/DATA.md). |

## Schema Map

Each domain's schema file lives beside the code that interprets it. The
`system schema` is the only cross-cutting, non-domain table set.

| Table/File/Object | Owner | Defined In | Used By |
|---|---|---|---|
| campaigns, artifact_slots | campaigns | `api/internal/campaigns/schema.sql` | campaigns repository/service; read by artifacts for slot admission |
| projects | projects | `api/internal/projects/schema.sql` | projects repository/service; read by artifacts to validate project references |
| drafts, draft_project_refs, revisions, requests, image_attachments | artifacts | `api/internal/artifacts/schema.sql` | artifacts repository/service; project ids are soft references; read by claims, review, and ledger |
| claims, evidence, citations | claims | `api/internal/claims/schema.sql` | claims policy engine; read by artifacts for the approval gate |
| post_types, activation_criteria, failure_modes | posttypes | `api/internal/posttypes/schema.sql` | posttypes validation; read by artifacts and review |
| review_runs, verdicts, challenges | review | `api/internal/review/schema.sql` | review service; read by artifacts for the approval gate |
| publish_records, coverage, subject_mentions, narrated_items, remediations, import_keys | ledger | `api/internal/ledger/schema.sql` | ledger reporting; written on publish, import, and remediation |
| system schema | infrastructure | `api/internal/database/system.sql` | API boot and cross-cutting DB setup |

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
| `marketing-crew/shared/*.jsonl` — publish log, campaign drafts, audience scans, mentions, improvements | JSONL | ledger | `CONTENTD-P0-013` — recurring, idempotent |
| `docs/marketing/strategy/CAMPAIGNS.md` — campaign entries and their artifact slots | Markdown | campaigns | `CONTENTD-P0-013` — one-time seed; canon stays operator-curated |
| `docs/marketing/catalogs/post-types/**` — type registry seed | Markdown | posttypes | `CONTENTD-P0-008` — seeded at boot from canon |
| Export | — | — | None planned. The API and `--json` CLI output are the export surface. |

### Idempotency

Re-import must never duplicate. The mechanism is a **content-addressed import
key**, unique-indexed:

```
import_key = hash(source_file, normalized_item)
```

Re-running an import is a no-op for anything unchanged; that *is* the diff, and
it needs no watermark, cursor, or state file.

**Deliberately not positional.** Line offsets are not stable keys. Every one of
these sources is a file a human or an agent rewrites and reorders at will, and
the first reflow would re-import an entire file as new.

**Accepted consequence.** An item edited in place hashes differently and imports
as a new record rather than updating the old one. Under an append-oriented
ledger that is correct — the edit is a new assertion. Fuzzy-matching edits back
onto existing records is a meaningfully harder system whose failure mode is
silent false merges.

### Imported history has no draft

Every imported publish record predates this scenario, so no draft produced it.
The `ledger` domain is also built before `artifacts` exists, which would
otherwise make the import unbuildable. The publish record's draft reference is
therefore **nullable by design** (D-012), and the two cases stay
distinguishable:

| Record shape | Meaning |
|---|---|
| Draft reference present | The post went through the campaign, claim, and review gates. |
| Draft reference absent | Imported history. No gate ever ran on it. |

Reporting must never present the second case as gated. Synthesising a
retrospective draft to fill the column would put a false approval trail in the
audit surface, which is the opposite of what the ledger is for.

### Import-source inventory (2026-07-28)

Phase 1 inspected the five read-only marketing-crew sources that the ledger
will import. The inventory is deliberately a measurement, not a corpus-size
gate: a zero-row publish log is expected and does not weaken import
correctness.

| Source | Rows | Observed record shape | Ledger interpretation |
|---|---:|---|---|
| `publish-log.jsonl` | 0 | No current rows | Future imported publish history. |
| `campaign-drafts.jsonl` | 4 | `draft_id`, campaign/audience/channel fields, sources, artifact body, hypotheses, creator/time | Imported draft history; never implied to have passed desk gates. |
| `audience-scans.jsonl` | 13 | `id`, timestamp/by/scope, observation, source refs, interpretation, honesty flags | Research observations for future coverage/context queries. |
| `published-scenario-mentions.jsonl` | 3 | mention id/time, subject, post URL/id, draft ref, channel/audience, description/excerpt | Subject familiarity and first-mention history. |
| `published-improvements-log.jsonl` | 0 | No current rows | Future narration history for scenario improvements. |

The import key is `sha256(source identifier + canonical source-relative path +
normalized JSON value)`. Normalization parses one JSONL line, recursively sorts
object keys, serializes compact UTF-8 JSON, and preserves array order. That
makes whitespace and object-key reformatting a no-op while treating a changed
assertion as a new append-only ledger item; source paths prevent equal payloads
from different logs colliding.

## Retention And Deletion

| Data | Delete Trigger | Retention Rule | Current Gap |
|---|---|---|---|
| Claim, evidence | None. | Permanent. | None — a claim outlives every draft citing it, which is what makes reuse and contamination reporting possible. |
| Publish record, subject mention, narrated item, remediation | None. | Permanent. | None — publish history and what was done about it are both the audit surface. |
| Draft, revision | None. Abandonment is a status, not a delete. | Permanent. | None. |
| Campaign, artifact slot | None. Closing is a status. | Permanent. | None. |
| Review run, verdict | None. | Permanent, with history. | None. |
| Coverage snapshot | Recompute. | Rebuildable cache. | None — derived entirely from publish records. |
| Post type registry | Reseed from canon. | Latest seed only. | None — canon is the source of truth. |
| Import key | None. | Permanent. | Deleting one would cause a re-import to duplicate. |

**Retention summary.** Only coverage snapshots and the post-type seed are ever
destroyed, and both are rebuildable. Nothing that records what was asserted or
what shipped is deleted. If a retention requirement ever demands deleting a
publish record, that is a change to the scenario's audit guarantee and belongs
in [`../internal/DECISIONS.md`](../internal/DECISIONS.md), not in a migration.

**Credentials.** This scenario stores none, in any table, in any form. Account
identity and platform credentials belong to Channel Manager and the `vault`
resource. A schema change that introduces a token column is a defect.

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


## Outreach persistence (2026-12-15)

- Owner: `outreach` domain in Content Desk. Canonical data/recovery contract: [`../domains/outreach/DATA.md`](../domains/outreach/DATA.md); machine catalog: [`../../../outreach/manifest.json`](../../../outreach/manifest.json).
- Registry JSON is tracked/reviewed; SQLite `outreach/outreach.db` owns operational state and is mirrored from registry with `outreach.py db sync`. Schema v4 is canonical in `outreach/schema/schema-v4.sql`; additive column upgrades are handled by `outreach_store._migrate` and `schema_migrations`.
- Backup bundles are written to the scenario's declared `data` storage surface (`data/outreach/backups/`), exclude private stores, verify every SHA-256 and SQLite integrity, and restore only to a staging directory. `outreach.py doctor` verifies integrity, registry/DB consistency, links, privacy and latest backup.
- The native read-side API domain (`api/internal/outreach`) opens `outreach/outreach.db` read-only; it creates no API-database tables and mirrors no operational state. `CONTENT_DESK_OUTREACH_DIR` can override the store directory for nonstandard runtime layouts.
