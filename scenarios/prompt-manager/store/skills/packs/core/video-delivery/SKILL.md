---
name: "video-delivery"
description: "Package and preserve the exact deliverable and its provenance across the owning scenarios: film folder/manifests, Video Studio library and production ledger, Asset Studio managed bytes, posters/thumbnails, channel variants and share copy—while keeping publishing and external contact operator-gated."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "delivery", "video-production", "video-review"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio", "asset-studio", "graphics-studio"]
    commands: ["video-studio register-location --help", "video-studio promote --help", "video-studio promote-asset --help", "video-studio productions stage --help", "python3 tools/media-production/film.py seal --help", "PYTHONPATH=scenarios/graphics-studio python3 -m poster_library --help"]
  origin:
    kind: "authored"
---
## Video capability: Packaging, Library and Delivery

Package and preserve the exact deliverable and its provenance across the owning scenarios: film folder/manifests, Video Studio library and production ledger, Asset Studio managed bytes, posters/thumbnails, channel variants and share copy—while keeping publishing and external contact operator-gated.

**Concern:** package, register, promote and deliver the finished film — The exact reviewed master has one authoritative durable home, honest provenance/rights, reusable packaging and audit trail, and no unapproved publishing/account action.

Record: `templates/video/capabilities/delivery.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set delivery=<route>` overrides a route with a recorded choice.

**Use when:** After the master/picture/audio and review artifacts exist, or alongside production so each stage artifact is registered promptly. Before handing a film to the operator, landing page, campaign or library. When creating channel variants, posters/thumbnails, share copy or measured outcome/variant records.

### Inputs and outputs

- **Inputs:** approved master/variants + hashes, film folder/manifest/stems/receipts, approved claims/share context/disclosure, poster/thumbnail requirements/channel, operator review/decision and production record
- **Outputs:** registered exact work/version with verified managed locations in Video Studio, promoted Asset Studio asset in review/release state with provenance, sealed film folder/render records/archived deliveries, compiled poster/thumbnail + floor evaluation, channel variants/share copy with disclosure; measured outcome records, remaining operator-only publishing actions stated clearly

### Choose a route

- **`video-studio` — Video Studio canonical library and production ledger** (`owner`: video-studio)
  - adapter `video-studio`; skill `video-studio`; scenarios `video-studio`
  - Use when: To register works/versions/locations, verify/promote managed storage, attach stage artifacts, store exact-version reviews, kits/proof and query inventory.
  - Strengths: Canonical works/versions/media/locations/reviews with SHA-256, multiple URI schemes (storage/file/asset/remote) and byte-range playback; Managed content-addressed storage; import/promotion; 9-stage production workbench with executable gates and exact-version review requirements; Formats/catalog/marketing registries; kits/proof/outcomes and public kit pages derived honestly from reviews/outcomes
  - Limits: Does not render or capture; it catalogs/orchestrates and keeps records; No media binaries in src/docs videos; managed storage resolved via api-core storage; Location verify/promotion needed; asset:// requires Asset Studio configuration
  - Commands/examples: `video-studio create-work --title <title> --category <category> --lane <lane> --format <format>` | `video-studio register-location <version-id> --uri file://<abs-path> --label review-master --rights own-work --retention reclaimable` | `video-studio promote <location-id>` | `video-studio review <version-id> --rating <0-10> --decision <decision> --feedback "<text>"` | `video-studio productions stage <production-id> <stage> --artifact <json> --status <status>` | `video-studio kits show <format>` | `video-studio outcomes --format <format>`
  - Read/source: `scenarios/video-studio/README.md`, `scenarios/video-studio/docs/USAGE.md`, `templates/video/craft/pipeline/stages.json`

- **`asset-studio` — Asset Studio managed bytes and release authority** (`owner`: asset-studio)
  - adapter `asset-studio`; skill `asset-studio`; scenarios `asset-studio`
  - Use when: When the film/master or poster should become a governed Asset Studio asset with durable bytes/provenance and in-review/release workflow.
  - Strengths: Durable BlobStore, asset identity/conformance, provenance and release authority; Range-capable content streaming; Video Studio promote-asset records asset:// location while Asset Studio keeps release authority
  - Limits: Admission is in_review; operator releases it—promotion is not publication; Don't duplicate Video Studio library metadata; use the shared asset seam; Asset Studio unavailable means keep local managed copy and report gap
  - Commands/examples: `video-studio promote-asset <location-id> --alt-text "<description>" --strategy rendered --media-type video/mp4` | `prompt-manager skill read asset-studio`
  - Read/source: `scenarios/asset-studio/skills/asset-studio/SKILL.md`

- **`film-folder` — Film folder manifest/stems/archive** (`owner`: tools/media-production/film.py)
  - Use when: For editable local delivery structure: immutable source, derived picture/text/stems, manifest, checksums, deliveries and timeline interchange.
  - Strengths: Folder contract + manifest + `seal`/`lint`/`check`/`swap-*`/`otio`; Preserves picture copy through audio swaps and archives deliveries with exact records; Supports re-edit without re-rendering picture
  - Limits: Local folder is not the durable canonical library; register/promote bytes to Video Studio/Asset Studio; Legacy baked-only files need migration; naming/charset rules matter; Does not package social posting or accounts
  - Commands/examples: `python3 tools/media-production/film.py init <folder>` | `python3 tools/media-production/film.py attach-picture --help` | `python3 tools/media-production/film.py seal <folder>` | `python3 tools/media-production/film.py lint <folder> --json` | `python3 tools/media-production/film.py check <folder> --json` | `python3 tools/media-production/film.py otio <folder>`
  - Read/source: `tools/media-production/film.py`, `templates/video/film-folder/README.md`, `templates/video/craft/film/`

- **`graphics-studio-packaging` — Poster/thumbnail packaging in Graphics Studio** (`owner`: graphics-studio)
  - skill `graphics-studio`; scenarios `graphics-studio`
  - Use when: For the packaging/cover/thumbnail that accompanies the film and its channel destination.
  - Strengths: Poster archetype/layout registry, seeded picker, typography/contrast checks and durable poster library; Compiled PNG/HTML sources with frozen files and floor evaluation via poster_library/poster.py; Channel surface geometry and legibility tooling
  - Limits: Poster rules are separate from film rules; packaging does not prove film quality; Copy must stay consistent with approved claims; no ungraded benchmark claims; Assets/fonts need allowed/licensed usage; avoid banned typefaces/artifacts
  - Commands/examples: `PYTHONPATH=scenarios/graphics-studio python3 -m poster_library pick --help` | `PYTHONPATH=scenarios/graphics-studio python3 -m poster_library compose --help` | `PYTHONPATH=scenarios/graphics-studio python3 -m poster_library show --help`
  - Read/source: `scenarios/graphics-studio/catalog/poster-archetypes.json`, `scenarios/graphics-studio/skills/graphics-studio/SKILL.md`

- **`channel-variants-and-outcomes` — Channel variants, share copy and measured outcomes** (`owner`: video-studio + operator)
  - skill `video-studio`; scenarios `video-studio`
  - Use when: When adapting the approved film to destination aspect/length/channel and recording outcomes/lessons.
  - Strengths: Variant axes/records and outcome ledger in Video Studio; kits/proof pages derived honestly; Subtitle/caption/sidecar/share copy carried with disclosure and source; Explicit channel constraints without inventing platform reach
  - Limits: Do not fabricate metrics/benchmarks; outcomes only from measured rows; proof pending until exact operator-rated film; Channel variants are separate exact versions/records and need review where material changes; No automatic uploads/posts/scheduling/account actions
  - Commands/examples: `video-studio productions variant-add <production-id> --axis <axis> --value <value>` | `video-studio outcomes --format <format>`
  - Read/source: `templates/video/craft/pipeline/variant-axes.json`, `templates/video/marketing/post-types.json`

- **`operator-gated-distribution` — Operator-gated publishing and external contact** (`owner`: operator)
  - Use when: Only after exact-version review/approval; never an automatic agent action.
  - Strengths: Preserves bright line: spending, outside contact/messages, credentials and unrecoverable deletion need explicit operator authority; Keeps publishing/scheduling/landing-page/Content Desk/brand canon edits outside film production unless separately authorized
  - Limits: No account creation, upload, post, schedule, message, paid promotion or credential action from this setup; Do not mutate brand-manager/landing-page/docs marketing canon or approve Content Desk drafts; Report remaining operator action honestly; blocked launch stays incomplete if approval missing
  - Read/source: `docs/concepts/AUTHORIZATION.md`, `docs/agent-system/RULES.md`

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Keep exact bytes with one authoritative owner:** Review masters live in Video Studio managed storage; promote selected bytes to Asset Studio with provenance (admitted `in_review`, operator releases later). Register `storage://`/`file://`/`asset://` locations with rights/retention/verification, never ship media binaries from temporary research folders or repo paths. Check locations verify and hashes match the reviewed version.
- **Preserve editable film structure and deliveries:** Use the film folder contract: immutable source, silent picture master, separate dia/mx/fx stems, sidecar captions/layers, manifest/checksums, archived deliveries/render records. Seal/lint/check and keep swaps picture-preserving. Don't overwrite earlier exports; archive revisions and retain failed/corrected evidence where useful.
- **Poster, thumbnail and share copy consistency:** Choose packaging from the Graphics Studio archetypes/layouts with a seed or explicit pin, compile the poster/thumbnail and pass poster floors; keep the same approved claim/disclosure and source truth. Share copy/channel variants derive from the approved truth/film, not invented numbers or hype. Packaging is not film proof; it accompanies the exact version.
- **Use the production ledger and its gates:** Document the brief, format/direction, script/package, previs, assets/capture, edit/text/audio, master/packaging, exact-version review and learn/outcome stages in Video Studio. Attach executable reports/artifacts (`artifact.launch_direction`, `lint_report`, `floor_report`, exact `version_id`+operator rating/decision). Block honestly; never fake a gate/review. Campaign style-key diversity and format proof stay derived from records.
- **Record outcomes only from measurement:** Variant records and outcomes aggregate only recorded production/published outcome rows; don't invent benchmarks or quote ungraded platform numbers. Feed repeated symptoms/lessons into format/capability/route/rule data (R8), not stale prose. Keep kit/proof pages pending until exact-version operator proof exists.
- **Stop at draft and local master; operator owns distribution:** Publishing, uploading, scheduling, posting, messaging/contact outside Vrooli, creating accounts, spending money, credentials, approving Content Desk drafts and mutating brand/landing/marketing canon are operator-only or separately authorized actions. State the remaining operator action clearly; an unapproved launch remains incomplete, and a direction study is not a final film.

### Quality signals

- Exact master work/version/location registered and verified; reviewed SHA matches the delivered/managed copy.
- Video Studio production stages/gates and artifacts are complete; review references the exact version with operator rating/decision.
- Asset Studio promoted copy (when used) is in review/release state with alt text/provenance; no temp-folder delivery.
- Film folder lint/check pass; editable stems and captions travel with the master.
- Poster/thumbnail floors pass and share copy/variants use approved claims/disclosure.
- No publishing/account/message/spend action occurred without explicit operator authority.

### Failure modes

- Deliverable only in a temporary research/output folder or committed media binary in repo.
- Wrong version reviewed or promoted; unverified location; missing rights/retention.
- One baked final losing editable source/stems/captions.
- Poster floor fail, banned font/artifact, or share copy claiming unverified performance.
- Treating promotion to Asset Studio as release/publication, or duplicating asset/library ownership.
- Auto-posting/scheduling/uploading/account creation or messaging without operator authority.
- Rewriting earlier exports as successes or losing unavailable baselines.
- Mutating brand/landing/marketing canon or approving Content Desk drafts from a film workflow.

### Extend this capability

Add or edit a route/capability JSON record under templates/video/capabilities/, keep the source and limits honest, then run `python3 tools/media-production/video_registry.py validate` and `python3 tools/media-production/video_registry.py sync-skills`. A new tool also needs an adapter record under templates/video/adapters/ when it is a reusable technology.

- Data paths: `templates/video/capabilities/delivery.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-review`, `video-edit`, `video-voice`, `video-music`, `graphics-studio`, `video-studio`, `asset-studio`

### Sources

- scenarios/video-studio/README.md
- scenarios/video-studio/docs/USAGE.md
- scenarios/asset-studio/skills/asset-studio/SKILL.md
- tools/media-production/film.py
- templates/video/craft/pipeline/stages.json
- scenarios/graphics-studio/skills/graphics-studio/SKILL.md
- docs/concepts/AUTHORIZATION.md
- docs/agent-system/RULES.md
- docs/research/video/external-skills-2026-12-16.md


### Guidance postures (skills are launchpads, not ceilings)

The production should record one posture (`strict`, `adaptive`, default, or `open`) and its guidance block. Hard invariants apply in every posture:
- Every input (footage, music, voice, imagery, fonts) has recorded rights and provenance; never use unlicensed third-party material.
- Every delivered version is an exact immutable file with hash and receipts; operator ratings bind to that version only.
- Technical floors (format, loudness, safe zones, typography, captions, export) remain blocking in every posture.
- Claims must be supported by the brief or supplied evidence; AI-generated material is disclosed as the destination requires.
- No demo, sample, draft, mock, status or placeholder labels appear in audience-facing frames; provenance stays in the manifest.
- Operator review authority and publish decisions are never replaced by agent or self scores.

- **strict** — Strict recipe: Follow the selected skills, format, approach and tool recipes closely, working around friction without changing the route.
- **adaptive** — Adaptive: Use the skills, style card and defaults as the starting route, then adapt or replace a step when evidence shows something materially better.
- **open** — Open / surpass: Treat skills, formats and style cards as reference material and a launchpad; compose the strongest result you can and record the departures and craft decisions.

What this skill owns:
- The destination, audience promise, hard invariants, failure modes and evidence pointers.
- A strong starting route with honest limits and extension instructions, not a closed checklist.
What the agent/production owns:
- The concrete directing choices for this brief: structure, visual grammar, references, cuts, sound and rhythm.
- Replacing or extending a route when evidence shows a materially better path, and recording every departure and stronger alternative.

Record every departure from selected guidance in `guidance.deviations` (`note`, `why`, `owner`) with the stronger alternative and why. `video_capabilities.py plan` and `video-studio quality prompt` resolve the same posture directive.

<!-- generated from templates/video/capabilities/delivery.json -->
