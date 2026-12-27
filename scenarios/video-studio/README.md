# Video Studio

Video Studio is Vrooli's canonical video library, multi-location media registry, format catalogue, exact-version review ledger, and production workbench.

It exists because generated videos should not live in one physical folder under the repository. Videos are runtime media artifacts: they belong in declared scenario storage (or Asset Studio, or a registered external/research location), while their works, versions, formats, reviews, provenance and locatable URIs are queryable and manageable through this scenario.

## What You Get

- **Works and exact versions** — canonical title, category, lane, format key, tags, collections, versions with role/status/origin, technical metadata and SHA-256.
- **Locations, not a single folder** — every media record can have multiple URI locations:
  - `storage://<scenario>/<class>/<subpath>` resolved through `api-core/storage`
  - `file://<absolute-path>` for registered external or temporary research files
  - `asset://<asset-id>` for Asset Studio-managed bytes
  - `remote://<reference>` for governed remote material
  Each location records scheme, availability, checksum, last verification, rights, retention policy and promotion state.
- **Managed promotion** — promote any local registered file into content-addressed Video Studio data storage; duplicates share one managed copy.
- **Content-addressed migration** — import the existing project catalog, copy project review masters into managed storage, keep originals as reclaimable provenance locations, and register research partials externally without copying them.
- **Exact-version operator reviews** — ratings/decisions/feedback attach to a version ID only. Re-importing a catalog does not duplicate imported reviews.
- **Quality ledger, production snapshots and guidance postures** — a deterministic content-hashed snapshot for every exact version records the linked production, format record, style card, what was **set vs seeded** (pins, seed, selected direction), guidance posture (`strict` / `adaptive` / `open`), skills, deviations, stage artifacts, floor-report audit, reviews and honest `unknowns`. Structured findings attach a facet/kind/severity/scope/decision/rating/root cause to one exact version; blocker/high findings auto-flag related productions in review (or review/draft versions) sharing an anchor production feature, and unresolved flags block the related review gate. Trust summaries expose evidence-backed states per format, approach, aesthetic, hook, style dimension, channel, skill, posture and technology. Vocabulary, postures, propagation weights and auto-flag policy live in `config/quality.json`.
- **Data-driven format catalogue** — sync `templates/video/formats/*.json` into SQLite and query format records from API/CLI/UI.
- **Production stage-gate workbench** — `productions` carry brief fields, a seeded style card, exact stage state (`brief → format → script → previs → assets → edit → master → review → learn`), artifact/gate records, and a campaign diversity guard. Sync `templates/video/craft/pipeline/style-dimensions.json` + `text/kits.json` to vary story device, caption kit, palette system, type treatment, motion language and sound palette; `POST /api/v1/productions/{id}/directions` generates three materially distinct directions (anchor / contrast / bold) with unique composite `style_key`s. Stage gates check data-driven required fields plus executable checks (`report_ok`, `floor_report`, `review_record`) and refuse an explicit pass when anything is missing or a report/review fails. The review check verifies the referenced exact version exists in the library with a matching operator review; `plan.flagship=true` requires 10/10 `publish_as_is`.
- **Marketing engine data** — sync `templates/video/marketing/{hooks,ad-formats}.json` and `templates/video/craft/pipeline/{stages,variant-axes}.json`: 6 hook archetypes, the complete 113-format Motion ad library (medium, funnel, family, description, use-when, mechanics, policy notes, hit-rate/leaderboard/spend-use/sample measurements and evidence grade), 7 variant axes, honest outcome records. Filter ad formats by family, medium, funnel, evidence grade or text search.
- **Variant factory + outcome ledger** — add cheap one-axis variants (`hook`, `opening_frame`, `proof_order`, `caption_family`, `cover`, `length`, `cta`) to a production and record status/outcome; values are validated against the synced axes. `GET /api/v1/outcomes` aggregates only measured outcome rows from produced/published variants.
- **Kit/proof pages** — `GET /api/v1/kits`, `GET /api/v1/kits/{format}` and the server-rendered `GET /kits/{format}` page build a dsrx-style public kit from the format record, hook mechanics, variant axes, operator-rated proof films and measured outcomes. A format carries derived proof status (`proven` after an exact-version operator rating ≥ 9.5 + publishable; otherwise `incubating`), and `GET /api/v1/formats/pick?proof=proven` filters to proven formats. No performance claims are fabricated.
- **Asset Studio byte seam** — `POST /api/v1/locations/{id}/promote-asset` pushes local bytes into Asset Studio with provenance and adds an `asset://<id>` location (Asset Studio admits it `in_review` and keeps release authority). When `ASSET_STUDIO_API_URL` is configured, `asset://` locations verify and stream through Asset Studio's Range-capable `/api/v1/assets/{id}/content` edge; Asset Studio also exposes that edge for in-review/released video and image assets.
- **Operator workspace** — Works opens the newest registered version. Review, inspect inputs and results, plan shots, edit layers and covers, and export from the same desk. Library holds separate capability studies. Quality opens on Reviews and then Attribution. See [operator workflows](docs/USAGE.md).
- **Storage Manager alignment** — uses `api-core/storage` and declares its runtime data surface in `.vrooli/service.json`; no video binaries are committed to the source tree.

## Choosing the next film

Library and Review open on film concepts. Scope tracks where material belongs. Purpose tracks why it exists. API and CLI callers can omit purpose to inspect every kind of work.

- Use `video-studio list --purpose concept --json` for standalone film ideas, including those without a cut. Use `video-studio review-queue --purpose concept --json` for reviewable cuts. Keep revisions on the same work.
- Use `--purpose showcase` for style or portfolio exercises and `--purpose supporting` for raw captures, probes, comparisons and secondary cuts. Review these through the same exact-version desk. A high score can inform format selection without adding a film to the slate.
- Set purpose on `create-work`. Omitted purpose preserves prior curation on reimport. New research folders imported from partial clips start as supporting. Other new work without a purpose starts unclassified. Use `classify --file seeds/work-purposes.json --dry-run` to inspect historical editorial choices. Applying a file overwrites the named fields, so use only the rows you intend to refile.
- Use `create-version --owner <producer> --manifest <path>` to retain a generation record with task, tools, known model IDs and source artifacts per cut. A producer identity alone does not establish which model did each task.

### Recover a full film from a joint review

Run `video-studio link-baseline <review-set-version-id> --manifest <standalone-video-manifest.json>` after verifying the original export. The manifest's deliverable ID identifies the concept and its SHA-256 must match the registered supporting version. The operation can seed a missing concept at the historical delivery date. Replays preserve existing briefs and edits. A baseline appears after the concept's own cuts using the same version ID, media, and source work ID. Imported set reviews stay on the original set. New individual reviews follow the exact version.

## Plan showcase coverage

Open Formats or run `video-studio showcases --count 3 --json`. The batch is a read-only plan across active formats. It prioritizes the fewest rated cuts, then the fewest examples. The full response includes the IDs, style keys when recorded, models by task, review evidence and next brief for each route. Use `video-studio showcases --format code-drawn-film` to inspect one route.

Review exercises in Review → Style showcases. The planner uses the most recent numeric operator or catalog-import verdict per exact version. A zero is a score. An unscored cut remains unrated. The route can be verified with a publishable score of at least 9.5/10 and no open high or blocker finding on the format or its showcase cuts. Each example retains its own verdict. Use `video-studio quality prompt --posture adaptive --format code-drawn-film` to include the current evidence when briefing the next production.

Record known model IDs with `create-version --models '{"edit":"model-id"}'`. Provide measured `--video-codec`, `--audio-codec` and the actual location `--rights`. Correct recorded metadata with `PATCH /api/v1/versions/{id}/metadata` using `models`, `video_codec` or `audio_codec`. Run `video-studio quality sync --version-id ID` after corrections to refresh the broader snapshot-based quality ledger. Its models dimension groups task and model together.

## Quick Start

```bash
vrooli scenario start video-studio
vrooli scenario wait video-studio

# Sync formats + pipeline stages + hook/ad-format/variant registries
video-studio registries sync --dir templates/video   # formats, stages, hooks, ad formats, adapters, capabilities, style dimensions
video-studio capabilities list
video-studio capabilities show edit

# Create a production, generate three distinct directions, select one, advance gates
video-studio productions create --title "Launch film" --campaign aquila-launch \
  --category product-launch --lane launch-films --seed 7 \
  --objective "Explain the workspace loop" --audience "local builders" \
  --offer "self-hosted automation" --success-metric "operator 10/10 publishable"
video-studio productions directions <production-id> --count 3 --seed 7
video-studio productions select-direction <production-id> 2
video-studio productions stage <production-id> brief
video-studio productions stage <production-id> format
video-studio productions show <production-id>

# Variant factory and public kit/proof pages
video-studio productions variant-add <production-id> --axis hook --value problem-first
video-studio kits list
video-studio kits show ui-launch-film

# Migrate the archived project catalog (managed copies + external partials)
video-studio import-catalog \
  --catalog scenarios/video-studio/seeds/video-library-catalog.json \
  --source-root /path/to/old/library \
  --mode managed

video-studio stats
video-studio list --scope project
video-studio list --scope research --limit 20
video-studio list --query chicken
```

After migration the canonical library lives in the scenario's storage data directory (`~/.vrooli/data/vrooli/video-studio/` by default), not in `docs/videos/`.

## API Surface

- `GET /health`, `GET /api/v1/health`
- `GET /api/v1/stats` — counts, bytes, schemes, retention, lanes, top-rated
- `GET /api/v1/works?scope=project|research|all&category=&lane=&status=&format=&tag=&q=&sort=&limit=&offset=`
- `POST /api/v1/works`, `GET /api/v1/works/{id}`, `PATCH /api/v1/works/{id}`
- `GET /api/v1/versions/{id}`, `GET /api/v1/versions/{id}/content`
- `POST /api/v1/versions/{id}/reviews`
- `POST /api/v1/versions/{id}/locations`
- `GET/POST/DELETE /api/v1/locations/{id}` (`/verify`, `/promote`, `/promote-asset`, `/content`)
- `POST /api/v1/import/catalog`
- `GET /api/v1/formats`, `POST /api/v1/formats/sync`
- `GET/POST /api/v1/collections`, `POST /api/v1/collections/{id}/items`
- `POST /api/v1/registries/sync`, `GET /api/v1/pipeline`, `GET /api/v1/hooks`, `GET /api/v1/ad-formats[/{id}]`, `GET /api/v1/adapters[/{id}]`, `GET /api/v1/capabilities[/{id}]`
- `GET /api/v1/channels[/{id}]`, `GET /api/v1/production-kits[/{id}]`, `GET /api/v1/styles[/{id}]`, `GET /api/v1/caption-kits[/{id}]` — reference channels, production kits, code-drawn styles and caption kits
- `GET /api/v1/library/coverage`, `GET /api/v1/library/item`, `GET /api/v1/library/references`, `POST /api/v1/library/references`, `DELETE /api/v1/library/references/{id}`, `GET /api/v1/library/prompt` — reference evidence per format/style/kit/capability and the commission brief for anything missing one
- `POST/GET /api/v1/productions`, `GET/PATCH /api/v1/productions/{id}`
- `POST /api/v1/productions/{id}/format/pick`, `POST /api/v1/productions/{id}/directions`, `POST /api/v1/productions/{id}/directions/select`, `POST /api/v1/productions/{id}/stages/{stage}`
- `GET/POST /api/v1/productions/{id}/variants`, `PATCH /api/v1/variants/{id}`
- `GET /api/v1/outcomes?format=&campaign=`
- `GET /api/v1/kits`, `GET /api/v1/kits/{format}`, `GET /kits/{format}` (server-rendered public kit page)
- `GET /api/v1/review/queue?status=&category=&lane=&q=` — exact primary versions ordered by review priority with latest review, open findings/flags and snapshot summary
- `GET /api/v1/quality/fix-queue?severity=&facet=` — prioritized, evidence-bound hillclimb work orders derived from open findings and related-work flags with owner, commands and acceptance criteria
- `GET /api/v1/quality/prompt?posture=&format=&production=&skills=&deviations=&ambition=` — resolved agent guidance prompt plus skills, invariants, deviations and open flags
- `GET /api/v1/quality/config`, `GET /api/v1/quality/snapshots?scope=&refresh=1`, `POST /api/v1/quality/sync`, `GET /api/v1/quality/snapshots/{version_id}`
- `GET/POST /api/v1/quality/findings`, `GET/PATCH /api/v1/quality/findings/{id}`, `GET /api/v1/quality/findings/{id}/propagation`, `POST /api/v1/quality/findings/{id}/propagate`, `POST /api/v1/quality/findings/{id}/resolve` (attaches fix version, closes related flags, gates `verified` on the fix version audit)
- `GET /api/v1/quality/flags?status=&target_kind=&target_id=&finding_id=`, `PATCH /api/v1/quality/flags/{id}`, `GET /api/v1/quality/trust`

## CLI

```bash
video-studio help
video-studio stats
video-studio list --scope all --query "beacon" --sort rating
video-studio show <work-id> --json
video-studio review <version-id> --rating 9.5 --decision publish_as_is --feedback "Ship it"
video-studio register-location <version-id> --uri file:///abs/path/clip.mp4
video-studio verify <location-id>
video-studio promote <location-id>
video-studio promote-asset <location-id> --alt-text "Launch film proof" --strategy rendered
video-studio formats sync --dir templates/video
video-studio registries sync --dir templates/video
video-studio productions list
video-studio productions show <id>
video-studio productions directions <id> --count 3 --seed 7
video-studio productions select-direction <id> 2
video-studio outcomes --format ui-launch-film
video-studio kits list
video-studio kits show <format-key>
video-studio ad-formats list --family demo-teaching --medium video --json
video-studio ad-formats show demo
video-studio capabilities list
video-studio capabilities show edit
video-studio channels list
video-studio production-kits list
video-studio styles list
video-studio caption-kits list
video-studio library coverage --kind caption --missing
video-studio library attach --kind format --id math-visual-essay --work format-ref-math-visual-essay-01
video-studio library prompt --kind format --id ugc-native-ad
video-studio studio plan --channel kurzgesagt --topic "the end of the universe"
video-studio studio episode plan --channel pbs-space-time --topic "why time slows near mass" --out ep.json
video-studio studio research from-episode --plan ep.json --out dossier.json
video-studio studio validate
video-studio review-queue --status unrated
video-studio classify --file seeds/work-classifications.json
video-studio quality config
video-studio quality prompt --production <production-id>
video-studio quality sync --scope project
video-studio quality snapshots --scope project
video-studio quality snapshot <version-id>
video-studio quality add <version-id> "The capture reads like a static slide." \
  --facet visuals --severity high --root-cause style-data --shared-entity aesthetic:japanese-swiss
video-studio quality propagation <finding-id>
video-studio quality propagate <finding-id> --target production:<id> --note "Re-render with readable product capture"
video-studio quality fix-queue
video-studio quality resolve <finding-id> --fix-version <version-id> --status verified --note "New exact master passes audit"
video-studio quality flags --status open
video-studio quality flag-update <flag-id> --status resolved --note "Fixed on the new exact version."
video-studio quality trust
```

Create or update a production's recorded guidance posture with `--posture strict|adaptive|open`, `--ambition "..."`, and optional `--guidance guidance.json`. The UI **Review** tab is the single Review desk: attention-ordered thumbnail queue, compact work header, exact-version thumbnail strip, stage with custom controls, animated filmstrip timeline with annotation/finding ticks and Mark in/out range, keyboard-first markup tools (`Space`, arrows, `V/Esc`, `B`, `P`, `D`, `F`, `I/O`, `1–4`, `A`, Enter), sticky **Feedback** rail (unified thread + minimal composer with optional Verdict, optional overall/aspect ratings, optional more detail, and identical thumbnail cards for automatic markup/frame/range evidence and manual attachments) and **Inputs** rail (visual brief/direction/skills/look/story/assets/checks + stage strip and focused inspector with raw records collapsed). The legacy Quality & review tab is retired; `quality fix-queue` and trust/ledger APIs remain for agent/CLI workflows.

The CLI locates the running API from `VIDEO_STUDIO_API_URL`, `API_BASE_URL`, or `API_PORT`. The synced catalogue holds 48 format records, 21 code-drawn film styles, 12 capability records and 20 technology adapters; `templates/video/channels/` holds 15 reference-channel decompositions and `templates/video/kits/` holds 9 production kits. Generated Prompt Manager skills include type, launch, capability, category, `video-style-*`, `video-channel-*` and `video-kit-*` references plus the thin `launch-video` destination skill.

The **long-form education** slice adds a `longform-education` format category (`math-visual-essay`, `science-animation-explainer`, `desk-science-explainer`, `history-narrative-documentary`, `video-essay`, `archive-documentary`, `clip-commentary`, `engineering-breakdown`, `tech-explainer-short`, `guided-lesson`), the `manim`, `lean-proof`, `clip-harvest` and `ai-avatar` adapters (all `planned` until proven), and the `video-sourcing` capability. See [education-capability-plan](../../docs/research/video/education-capability-plan-2026-12-22.md) and the `video-studio-capability` skill.

## Documentation Map

- [PRD](PRD.md) — goals, users, scope and success criteria.
- [Data and Storage](docs/DATA.md) — tables, URI rules, migration and retention model.
- [UI and CLI Guide](docs/USAGE.md) — operator workflows for finding, playback, review and promotion.
- [Seed Catalog](seeds/video-library-catalog.json) — archived metadata from the temporary `docs/videos/` migration source.

## Video capabilities and ownership

Video production is composed from small capability records in `templates/video/capabilities/` (`research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `review`, `delivery`) generated into Prompt Manager skills and planned with `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>`. Records are open, seeded/overridable route catalogs with honest limits and extension steps; a new tool or approach is a data record (+ adapter when reusable), not engine code. See `templates/video/capabilities/README.md` for the full ownership map.

Within that split, **Video Studio owns durable video-domain state and operations**: works/versions/media/locations/reviews, production snapshots, structured quality findings/flags/trust, synced format/style-dimension/capability/adapter registries, the 9-stage production ledger and executable gates, kits/proof/outcomes and playback. Snapshots carry the production recipe, guidance posture and skills, set-vs-seeded choices, stage artifacts, floor reports, **source provenance inventory** (paths, kinds, sizes and small-file hashes beside the recorded owner run/manifest) and explicit unknowns; a `classify` command applies editorial historical format/campaign triage without inventing production provenance. Shared entities (`format:`, `aesthetic:`, `campaign:`, `code_style:`, `work:`, etc.) let an operator tie a facet finding to a shared quality and flag related historical deliverables automatically. Guidance postures keep skills as launchpads: `strict` follows the selected recipe, `adaptive` starts from it and replaces steps when evidence is better, and `open` treats skills/formats/style records as reference material while keeping the hard invariants (rights, truth/claims, disclosure, technical floors, exact-version evidence, operator review authority). Code-drawn styles come from `templates/video/styles/catalog.json` and render through the deterministic HTML Film adapter (`templates/video/code-film/`); `tools/media-production/review_packet.py` can export a read-only operator review packet over the live API while canonical state stays here. Video Studio does not capture, render or author media; specialist scenarios own those capabilities and their tools, and `templates/video/` + `tools/media-production/` + `packages/video-floors/` hold shared authored data, local craft tools and checks. Publishing/scheduling/account actions and Content Desk approval remain operator or owning-channel authorities, never automatic Video Studio actions.

## Architecture and Ecosystem Fit

- **Video Studio** owns video works/versions, formats/style metadata, locations, reviews, search and the production workbench.
- **Asset Studio** remains the durable asset byte/provenance/release authority for promoted media referenced with `asset://`.
- **Prose Studio** owns scripts and narration situations; **Audio Tools** owns voice/music/SFX; **Image Tools / Graphics Studio** own stills/posters/thumbnails.
- **Research Desk / topic runs** remain temporary sources registered as `file://` locations with research retention; they are never copied into git.
- **Storage Manager** observes this scenario's declared `data` storage entry and can coordinate census/retention/cleanup.

## Review settings

Open **Review settings** using the gear (`/?tab=settings`) to configure Personal Planner sessions and Notification Hub reminders for the installation’s shared video library. The worker checks the project review queue every five minutes and after a settings change. It counts unrated videos, revisions and flagged work among the most recent 500 projects. Approved work drops out.

By default Personal Planner gets one daily request when work is waiting, estimated at ten minutes per video and capped at thirty minutes per session. Choose up to three sessions. Notification Hub can send one fallback reminder between 8 am and 6 pm server time when Planner is not reminding you. Both features start enabled. Settings persist in the library SQLite database. Links open `/?tab=review` using the Tunnel Manager route when available. Set `VIDEO_STUDIO_PUBLIC_URL` to override the discovered origin.
