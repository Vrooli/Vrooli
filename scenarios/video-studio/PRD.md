# Video Studio PRD

## Problem

Video output accumulated as loose files across research runs, output folders, and a temporary `docs/videos/` copy inside the repository. That mode had five failures:

1. **Wrong storage shape** — hundreds of megabytes of mutable media lived in the source tree, contrary to `docs/scenarios/storage.md`.
2. **No canonical identity** — review bundles, recuts, aspect-ratio variants and aliases were hard to distinguish; exact-version ratings were buried in deliverable manifests.
3. **No queryable library** — finding a film by title, lane, rating, owner, SHA, or availability required running Python discovery scripts.
4. **No location model** — the library assumed every video should be copied into one physical folder. In reality media lives in scenario storage, Asset Studio, external research locations, or remote references.
5. **No review/promotion workflow** — operators could not view a film, rate the exact version, verify its bytes, or promote a review master into managed storage from one surface.

## Goals

- Make Video Studio the **canonical library and workbench** for video works, versions, formats, locations and reviews.
- Keep bytes in **declared storage** (or registered external locations), never in tracked repo paths.
- Make any video easy to find and play regardless of where its bytes live.
- Preserve exact-version provenance and operator feedback without inventing AI scores.
- Keep adding formats and technologies **data-driven**: adding a `templates/video/formats/*.json` record and syncing is enough to make it queryable.
- Align with ecosystem ownership: Video Studio catalogs/orchestrates; Asset Studio owns managed asset bytes/provenance; specialist scenarios own scripts, audio, graphics and capture.

## Non-goals (current slice)

- Building a timeline editor or video renderer inside this scenario.
- An authenticated multi-tenant public portal (operator/local scenario first).
- Automatic publishing or social account actions.
- Replacing Asset Studio's asset identity/conformance/release domain.
- Deleting original research material automatically.

## Users and Jobs

- **Operator / creative director**: browse all videos, filter by lane/status/rating, play exact versions, rate/review, compare, decide what to promote.
- **Producer / agent**: register new outputs by location, search existing works, sync new format declarations, inspect provenance and verification state.
- **Ecosystem scenarios**: query works/versions/locations and cite a stable work/version/location identity instead of copying paths.

## Functional Requirements

- **Works/versions/media/reviews**: SQLite schema with foreign keys; versions preserve role, status, origin, owner, deliverable ID, manifest path, aliases, technical metadata and SHA-256.
- **Locations**: multiple locations per media record; schemes `storage`, `file`, `asset`, `remote`; availability, verified checksum/size/time, rights, retention, managed flag, promotion status.
- **Resolution and playback**: resolve `storage://` through `api-core/storage` (variant-aware scenario namespace), `file://`, and `asset://` through Asset Studio's Range-capable content edge when configured; serve local content with byte-range support; refuse unavailable non-local schemes with an explicit conflict.
- **Promotion**: copy a resolvable local location into content-addressed managed storage and add a managed location on the same media record; mark the source promoted. Also push local bytes into Asset Studio via Connect JSON with provenance (`promote-asset`), recording an `asset://` location while Asset Studio retains release authority.
- **Verification**: stream-hash local bytes (and Asset Studio blobs when configured), update availability and verified metadata.
- **Catalog import**: transform a video catalog into works/versions/media/locations/reviews; managed mode copies project videos + thumbnails while preserving originals; reference mode registers files only; partials are registered as research-scope material without copying; re-import is idempotent.
- **Formats sync**: upsert JSON format records keyed by format id; expose them through list/show UI.
- **Collections and tags**: curate works without duplicating versions.
- **Stats/search**: count works/versions/media/locations/formats/bytes, group by scope/category/lane/status/scheme/retention, and surface top rated versions.
- **Production workbench**: productions with brief fields, seeded style card over orthogonal style dimensions, campaign diversity guard, three materially distinct generated directions (anchor / contrast / bold), ordered stage gates (brief → format → script → previs → assets → edit → master → review → learn), stage artifacts/gate reports, executable `report_ok`/`floor_report`/`review_record` checks, exact-version review verification, flagship 10/10 `publish_as_is` enforcement and honest pass/block behavior.
- **Marketing engine**: synced hook archetypes, curated ad formats, variant axes, one-axis variant records with status/outcome, measured outcome ledger, derived format proof status (`proven` vs `incubating`), and generated public kit/proof pages that report `pending` until an exact-version operator-rated proof film exists.
- **Technology adapters**: data-driven adapter records declare capability, inputs, outputs, aspect ratios, deterministic seed/source-export/receipt support and status for Remotion, HyperFrames, Blender, Three.js, FFmpeg, Minecraft/Roblox production, Browser/Device capture, Image/Audio/Prose/Asset/Video Studio. Adding a technology is one JSON record + registry sync.
- **Interfaces**: REST API, Go CLI, React UI with playback, filters, stats, detail modal, location verify/promote, review form, production pipeline, kits and formats catalogue.

## Non-functional Requirements

- Runtime data resolves outside the repo through `api-core/storage`; `.vrooli/service.json` declares the data storage entry and budget.
- No production video binary is written into `scenarios/video-studio/` or `docs/videos/`.
- Category-scoped storage remains variant-aware via `storage.ScenarioNamespace`.
- Import is deterministic and idempotent for works/versions/reviews/locations.
- Local media streaming supports HTTP Range requests for browser seeking.
- Tests cover URI parsing, storage resolution/dedupe, managed and reference imports, range playback, reviews, location verify/promote, Asset Studio promotion/proxy, non-local reference handling, format sync, works/collections, direction distinctness, executable stage checks, exact-version review matching and the outcome ledger.

## Success Criteria for This Slice

1. All 79 project videos from the temporary catalog are registered as project works/versions with managed copies in the scenario data directory and originals preserved as provenance locations.
2. All 396 research partials are registered as queryable research-scope versions pointing at their external files.
3. The temporary `docs/videos/` media binaries are removed from the repository; only a pointer/audit note and the seed metadata remain.
4. The UI/API/CLI can find videos by text, lane, category, status, score and location; play them; verify bytes; promote external files; and record exact-version reviews.
5. Storage Manager sees one declared durable data entry with a budget; no repo-tracked media binaries remain.
6. Flagship productions can generate and select three materially distinct seeded directions; script/edit/master/review gates reject missing reports, failed floors, faked or mismatched reviews and flagship < 10/10; measured outcomes and derived format proof status are queryable; Asset Studio promotion and `asset://` streaming work when configured.
