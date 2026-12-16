# Video Studio Data and Storage Model

## Storage Policy

Video Studio follows `docs/scenarios/storage.md`:

- The scenario source tree holds code, SQLite schema (created at startup), seeds, docs and tests.
- Mutable runtime state lives in the canonical `api-core/storage` **data** class, resolved for the scenario's variant-aware namespace (`~/.vrooli/data/vrooli/video-studio/` by default).
- `.vrooli/service.json` declares the `data` storage entry (non-regenerable, 25 GiB alarm budget).
- No video binaries are committed to the repo or copied into `docs/videos/`.

## Database

SQLite database is opened via `database.Connect` with `Driver: database.DriverSQLite, Scenario: "video-studio"`. It is created outside the source tree.

Tables:

| Table | Purpose |
|---|---|
| `works` | Logical films/titles/collections of versions: title, summary, category, lane, format_key, campaign, status, scope (`project` or `research`). |
| `versions` | Exact cuts/exports: version label, role, kind, status, origin, owner, deliverable ID, manifest path, technical/video metadata, SHA-256, aliases. |
| `media` | Media artifacts attached to a version (`picture`, `thumbnail`, etc.) with technical metadata and checksum. |
| `locations` | One or more locators per media record with scheme, storage fields, availability, verified checksum/size/time, rights, retention, managed flag and promotion status. Unique on `(media_id, uri)`. |
| `reviews` | Exact-version reviews: reviewer, optional rating, scale, decision, feedback, source (`catalog` or `manual`), reviewed date. |
| `tags` / `work_tags` | Curation tags for works. |
| `collections` / `collection_items` | Curated groups of works (campaign kits, showcases). |
| `formats` | Synced format records from `templates/video/formats/*.json` stored as JSON. |
| `pipeline_stages` | Synced stage-gate definitions from `templates/video/craft/pipeline/stages.json`: order, required dot-paths, executable `checks` (`report_ok`, `floor_report`, `review_record`), gate text, outputs. |
| `style_dimensions` | Synced orthogonal style options from `templates/video/craft/pipeline/style-dimensions.json` and `templates/video/craft/text/kits.json`: kind (`story_device`, `palette_system`, `type_treatment`, `motion_language`, `sound_palette`, `text_kit`), id, guidance, category suitability and full payload. |
| `hooks`, `ad_formats`, `variant_axes` | Synced marketing registries from `templates/video/marketing/` and `templates/video/craft/pipeline/`. |
| `adapters` | Synced technology adapter records from `templates/video/adapters/*.json`: kind, owner, capabilities, inputs, outputs, aspect ratios, deterministic seed/source-export/receipt flags, cost, status. |
| `productions` | Production workbench records: brief/objective/audience/offer/success metric, campaign/product/lane, format/ad-format/hook, seed, style card, brief, plan, status, current stage. |
| `production_stages` | Per-production stage status (`pending`, `in_progress`, `passed`, `blocked`), artifact JSON and latest gate report (required/missing fields). |
| `production_variants` | One-axis marketing variants with status (`planned`, `produced`, `published`, `retired`) and measured outcome JSON. `productions` also stores `posture` and `guidance_json` for the recorded generation guidance posture, skills, ambition and deviations. |
| `production_snapshots` | One content-hashed deterministic snapshot per exact version (`snapshot_id`, linked `production_id`, JSON with set-vs-seeded style provenance, guidance, compact stage artifacts, floor reports, **source provenance inventory** beside the recorded owner/manifest, shared entities for related-work propagation, evidence and unknowns). |
| `quality_findings` | Structured exact-version review findings: facet, kind, severity, status, decision, statement, scope, root cause/shared entity, rating, tags, linked versions, fix version/verified timestamp, resolution note, snapshot id, source and append-only history in the JSON record. The fix queue is derived from open rows and flags rather than a duplicate table. |
| `quality_flags` | Propagation investigation flags targeting a related production or version, with matched features, score, why, note and history; unique per finding/target. Unresolved production flags block the stage gate. |
| `import_runs` | Audit log of catalog imports. |

The quality vocabulary, guidance posture directives, hard invariants, trust-state definitions, propagation feature weights and auto-flag policy live in `config/quality.json`; `templates/video/guidance/postures.json` is the shared launchpad contract for planners/skills and is validated for drift against it. API/CLI/UI read that data instead of duplicating enums. `seeds/work-classifications.json` records editorial format/campaign grouping for historical works; it is applied with `video-studio classify` and is not a claim about their original creation recipe.

## Location URIs

A media record can have several locations; each media role has at least one playable/reference locator.

| Scheme | Form | Resolution | Managed |
|---|---|---|---|
| `storage` | `storage://<scenario>/<class>/<subpath>` | `api-core/storage` resolver; own scenario uses variant-aware namespace | Usually yes for `video-studio` |
| `file` | `file:///abs/path` | Local filesystem; registered external/research source | No |
| `asset` | `asset://<asset-id>` | Referenced to Asset Studio; when `ASSET_STUDIO_API_URL` is configured, Video Studio verifies and proxies playback through Asset Studio's Range-capable `/api/v1/assets/{id}/content`; otherwise a metadata-only reference (409 on content) | No (owned by Asset Studio) |
| `remote` | `remote://<provider>/<id>` | Governed external reference | No |

Managed Video Studio copies are content-addressed:

```
<data>/media/<sha256[:2]>/<sha256>.<ext>
<data>/media/thumbnails/<sha256[:2]>/<sha256>.<ext>
```

The stored URI is `storage://video-studio/data/<relative-path>`. Because the path is derived from the SHA-256, repeated imports or promotions share one managed copy.

### Location Metadata

- `available`: `true`, `false`, or `null` (unknown / not locally verifiable)
- `verified_checksum` / `verified_size_bytes` / `verified_at`
- `rights`: `own-work`, `research-internal`, etc.
- `retention`: `durable`, `reclaimable`, `research-ephemeral`
- `promotion_status`: `managed`, `external`, `promoted-source`
- `managed`: whether Video Studio owns a durable copy

## Migration from `docs/videos/`

The temporary `docs/videos/` library was a migration source, not the destination:

1. `catalog.json` was copied to `seeds/video-library-catalog.json` (metadata only).
2. Import in `managed` mode copied each project video and thumbnail into content-addressed managed storage and created `storage://video-studio/data/...` locations.
3. Original deliverable/research paths were preserved as `file://` provenance locations marked `reclaimable`.
4. The 396 research partials were registered as `research`-scope works/versions with `file://` locations marked `research-internal` / `research-ephemeral`; their bytes were not copied.
5. The `docs/videos/` binaries, thumbnails and generated HTML gallery were removed; a pointer README and the audit document remain.

## Retention and Cleanup

- `promote-asset` pushes local bytes into Asset Studio's BlobStore via Connect JSON with provenance; Asset Studio records the asset `in_review` and keeps release authority, while Video Studio adds an `asset://` location with source-naming/hash metadata and marks the source `promoted-asset`.
- Managed masters/thumbnails are `durable` and non-regenerable; do not prune automatically.
- External original/duplicate files are `reclaimable`; cleanup can be delegated to Storage Manager once the owner confirms the managed copy.
- Research partials are `research-ephemeral` and stay under research topic runs.
- Re-verification updates availability and checksum state without deleting registered references.

## Concurrency and Integrity

- SQLite uses WAL and foreign keys; the API pool is single-writer (`MaxOpenConns=1`) for deterministic local writes.
- Managed copy writes go through a temp file + fsync + rename.
- Location verification hashes file content streaming and records the timestamp.
- `media_id + uri` uniqueness prevents duplicate locator rows; deterministic location IDs make repeated upserts idempotent.
