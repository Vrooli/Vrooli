# Video Studio Usage Guide

## Starting

```bash
vrooli scenario start video-studio
vrooli scenario wait video-studio
make -C scenarios/video-studio open   # opens the UI in a browser
```

The UI is served by the scenario at `UI_PORT`; the Go API is at `API_PORT`. The UI server proxies `/api/*` and `/health` to the API.

## Finding Videos

In the UI:

1. Choose **Scope**: Project works (deliverables/demos/ads), Research partials, or All material.
2. Search by title, work/version ID, owner path, deliverable ID, or SHA-256.
3. Filter by category, lane and status; sort by title, rating, recency or duration.
4. Click a card to open the player and detail panel.

In the CLI:

```bash
video-studio list --scope project --lane game-stories
video-studio list --scope all --query "chicken"
video-studio list --sort rating
video-studio show <work-id> --json
```

## Playback

The API streams registered local locations with HTTP range support:

- `GET /api/v1/versions/{version-id}/content` — preferred playable location for a version
- `GET /api/v1/locations/{location-id}/content` — exact location (`?download=1` adds attachment header)

`asset://` locations resolve through Asset Studio's Range-capable `/api/v1/assets/{id}/content` edge when `ASSET_STUDIO_API_URL` is configured; without it (and for `remote://`) they remain metadata references and streaming returns `409 non_local_reference` because the owning provider holds the bytes.

## Registering New Material

Create a work (optional version shell):

```bash
video-studio create-work --title "New Launch Film" --category product --lane launch-films \
  --format ui-launch-film --tags launch,flagship
```

Register a location on an exact version:

```bash
video-studio register-location <version-id> \
  --uri file:///abs/path/to/master.mp4 \
  --label review-master --rights own-work --retention reclaimable
```

Registration verifies the file by default. Use `--no-verify` for slow or unavailable files.

Register a managed storage location directly:

```bash
video-studio register-location <version-id> \
  --uri storage://video-studio/data/media/ab/<sha>.mp4 --managed
```

## Promoting to Managed Storage

A registered external file can be promoted at any time:

```bash
video-studio promote <location-id>
```

This copies bytes into content-addressed managed storage and adds a `storage://video-studio/data/...` location (`managed=true`, `durable`). The source location's promotion status becomes `promoted-source`.

In the UI, open a work, find the location row and click **Promote to managed**.

## Promoting Bytes to Asset Studio

Push a locally resolvable location into Asset Studio's managed BlobStore with provenance:

```bash
video-studio promote-asset <location-id> \
  --alt-text "A launch film showing one workspace workflow" \
  --strategy rendered --media-type video/mp4 --parameters '{"fps":30}'
```

Set `ASSET_STUDIO_API_URL` (or pass `--asset-studio-url`). Asset Studio admits the bytes `in_review`; the operator releases the asset there after the normal verdict. Video Studio records a parallel `asset://<asset-id>` location and marks the source `promoted-asset`; subsequent verify/playback proxies through Asset Studio when configured.

## Reviewing Exact Versions

Reviews are attached to a version ID, never to a title or bundle:

```bash
video-studio review <version-id> --rating 9.5 --decision publish_as_is \
  --feedback "Strong hook; publishable after caption pass."
```

In the UI, the detail panel shows existing reviews and lets you submit a rating (0–10), decision (`publish_as_is`, `revise`, `reject`, `baseline`) and feedback.

### Review room

The **Review room** tab lists the exact primary version of every project work, ordered by attention needed (`needs_investigation`, `needs_revision`, `unrated`, `rated`, `publish_ready`). Selecting a showing loads a large exact-version player, its full supply-chain dossier (direction/configuration, guidance posture with recorded skills/deviations, what was set vs seeded, stage evidence and floor reports, provenance inventory and honest unknowns), existing reviews, exact-version rating with "save & next unrated", facet finding composer with shared-entity datalist suggestions, open findings and related flags. High/blocker findings still auto-flag related work and block its review gate until resolved.

```bash
video-studio review-queue
video-studio review-queue --status unrated
video-studio review-queue --status needs_investigation --json
video-studio quality fix-queue
video-studio quality fix-queue --severity high --json
```

### Closed-loop fix queue and resolution

`quality fix-queue` derives prioritized work orders from the live ledger: open findings (with related flags attached), plus any open related-work flags as their own investigation target. Each work order carries facet/severity/status, statement and desired outcome, root-cause class/owner, score/priority, linked commands (including the resolved `quality prompt` and snapshot inspection commands), related targets and explicit acceptance criteria.

When a new exact version fixes a finding, resolve it instead of editing history:

```bash
video-studio quality resolve <finding-id> \
  --fix-version <new-version-id> --status verified \
  --note "Added the missing sixth tile; new exact version passed audit."
```

`resolve` requires a different version under the same work; `verified` is gated on that version's production snapshot having a passed audit report. It records the fix version, timestamp, SHA-256 evidence and history, closes the related flags created from the finding by default (use `--keep-flags-open` to leave them), and unblocks dependent review gates. Use `--status fixed` before audit evidence exists, then verify later.

### Quality ledger, supply chain and facet feedback

Ratings answer "how good is this exact version?". Structured findings answer "what specifically is wrong, in which facet, and what related work must be investigated?". The vocabulary lives in `config/quality.json`.

Rebuild production snapshots and inspect one exact version's supply chain:

```bash
video-studio quality sync --scope project
video-studio quality snapshots --scope project
video-studio quality snapshot <version-id>
```

A snapshot captures the linked production, format record, style card (including a `code_style` record when the film uses a code-drawn style), **set vs seeded** pins/seed/direction, guidance posture and skills, deviations, selected stage artifacts, floor-report audit, **source provenance inventory** (metadata and small-file hashes discovered beside the recorded owner run and deliverable manifest), reviews and explicit `unknowns`. Historical editions report unrecorded provenance honestly instead of inventing values. The **Quality & review** tab exposes the provenance inventory on each exact-version snapshot.

Historical works can be triaged into formats/campaigns without inventing production provenance:

```bash
video-studio classify --file seeds/work-classifications.json --dry-run
video-studio classify --file seeds/work-classifications.json
```

The seed is editorial classification only; it makes filters, review-queue grouping and related-work propagation useful for the historical library. Snapshots also carry `shared_entities` such as `format:ui-launch-film`, `campaign:minecraft-chicken`, `aesthetic:japanese-swiss` and `code_style:paper-lightbox`, so a finding with `--shared-entity format:ui-launch-film` can auto-flag related works even when they have no linked production.

Record a finding tied to one exact version and facet:

```bash
video-studio quality add <version-id> "The product capture is too small and reads like a static slide." \
  --facet visuals --severity high --root-cause style-data --shared-entity aesthetic:japanese-swiss \
  --decision revise --rating 7.5 --tag capture,scale
```

Blockers/high findings automatically flag related productions whose stage is `review` (or related `review`/`draft` versions) when they share an anchor production feature (for example same aesthetic + format, style key, story device, motion language or hook). Flags are visible with:

```bash
video-studio quality findings --status open
video-studio quality propagation <finding-id>
video-studio quality propagate <finding-id> --target production:<related-id> --note "Re-render with a readable capture"
video-studio quality flags --status open
video-studio quality flag-update <flag-id> --status resolved --note "Fixed and verified on the new exact version."
```

An unresolved flag blocks the related production's stage gate until it is resolved or dismissed. Open blocker/high findings on the reviewed version also block a review-stage pass. Trust reflect evidence, not taste: a format/style dimension becomes `audit-passed` when automated floor reports pass, `verified` when an exact-version operator rating of 9.5+ with a publishable decision exists and no open high finding is tied to it, and `experimental` when evidence fails or open high findings exist.

### Guidance postures: skills are launchpads, not ceilings

Create or update a production with an explicit, recorded posture and guidance:

```bash
video-studio productions create --title "Launch film" --campaign aquila-launch \
  --format ui-launch-film --seed 7 --posture open \
  --ambition "Make the sharpest launch film this format has seen" \
  --objective "Explain the workspace loop" --audience "local builders" \
  --offer "self-hosted automation" --success-metric "operator 10/10 publishable"

video-studio productions update <production-id> --posture adaptive \
  --guidance guidance.json
```

`strict` follows the selected recipe closely; `adaptive` (default for new productions) starts from it and replaces steps when evidence shows something better; `open` treats skills, formats and style cards as reference material while keeping the hard invariants in `config/quality.json` (rights, truth/claims, disclosure, technical floors, exact-version evidence and operator review authority). Deliberate departures belong in `guidance.deviations` with the stronger alternative and why. The production modal in the UI shows the active directive, skills, deviations and ambition and lets you change posture before the next revision. Historical productions without recorded guidance appear as `unrecorded` with unknowns in their snapshots.

Research is independent of creative freedom. New productions default to research first. Use `--research first|local|none` on `productions create` or `productions update` to save the choice in `guidance.research`. The same flag on `quality prompt` previews a one-time override. Without a saved choice the prompt uses `default_research` from `config/quality.json`. Historical snapshots retain unknowns. This setting directs the agent. It does not run searches or attest to completed research. Save sources, timecodes and decisions under `guidance.references` before capturing the version.

Resolve the agent prompt for a production or explicit context.

```bash
video-studio quality prompt --research local --posture open --format ui-launch-film
video-studio quality prompt --production <production-id> --json
```

The prompt combines the posture template, selected skills, hard invariants, recorded deviations and any open production flags so an agent starts from the same guidance the snapshot records. The same posture directives live in `templates/video/guidance/postures.json` and are appended to every generated format, capability, launch and style skill; `video_registry.py validate` fails if the template contract drifts from `config/quality.json`.

### Operator review packet

Generate a read-only presentation packet over the live library for quick scanning and playback while keeping all canonical state in Video Studio:

```bash
python3 tools/media-production/review_packet.py \
  --api-url http://127.0.0.1:19541 --ui-url http://localhost:23383 \
  --out artifacts/video-review-2026-12-16
```

The packet embeds the review queue, newest proof films, exact-version players, supply-chain snapshots, provenance inventories, ratings/findings and direct links to open the exact work in Video Studio Review room (`/?tab=review&work=<work-id>`). It is generated presentation only; ratings, findings, propagation and media bytes stay in Video Studio / Asset Studio.

## Formats

Formats are data; the source of truth is `templates/video/formats/*.json`.

```bash
video-studio formats sync --dir templates/video
video-studio formats list
```

Adding a format:

1. Add/update the JSON record in `templates/video/formats/`.
2. Validate/sync skills with the repository registry tool.
3. Run `video-studio formats sync --dir templates/video`.
4. The UI **Formats** tab and API immediately reflect the new record.

## Verification and Maintenance

```bash
video-studio verify <location-id>
curl -s "$(vrooli scenario status video-studio --json | jq -r '.api_url')/api/v1/stats" | jq
```

Checks that fail (missing files) mark `available=false` but keep the record and its provenance.

## Productions, stage gates and style diversity

Sync registries (formats, pipeline stages, hooks, ad formats, variant axes):

```bash
video-studio registries sync --dir templates/video
```

Create a production and let the seeded style picker choose a format/aesthetic/hook, with the campaign diversity guard avoiding a duplicate signature among active productions in the same campaign:

```bash
video-studio productions create \
  --title "Launch film — next revision" --campaign aquila-launch \
  --category product-launch --lane launch-films --seed 7 \
  --objective "Explain the workspace loop" --audience "local builders" \
  --offer "self-hosted automation" --success-metric "operator 10/10 publishable"
```

Show it and submit stage artifacts:

```bash
video-studio productions show <production-id>
video-studio productions stage <production-id> brief
video-studio productions stage <production-id> format
video-studio productions stage <production-id> script --artifact script-artifact.json
```

A stage passes only when its data-driven required fields are present *and* its checks pass (`report_ok`, `floor_report`, `review_record`); an explicit `--status passed` is rejected with the missing fields, check issues and details. Passing the current stage advances the production to the next stage and marks it `in_progress`. Script stage expects `artifact.lint_report` (output of `script_lint.py --json`); edit expects `artifact.edit.floor_report`; master expects `artifact.master.floor_report`; review expects `artifact.review.version_id/operator_rating/decision` matching an actual exact-version review in the library. Standard films need ≥ 9.5 and publishable; `plan.flagship=true` requires 10/10 `publish_as_is` on the referenced version; no AI score is substituted.

Generate and select three materially distinct flagship directions (anchor / contrast / bold; unique style keys across format, aesthetics, hook, story device, caption kit, palette, type, motion and sound):

```bash
video-studio productions directions <production-id> --count 3 --seed 17
video-studio productions select-direction <production-id> 2
```

Re-pick a single style card with pins (aesthetic/hook/format/story device/kit/etc.):

```bash
video-studio productions pick-format <production-id> --seed 9 --format ui-launch-film --aesthetic botanical
```

## Variant factory and kit pages

```bash
video-studio productions variant-add <production-id> --axis hook --value problem-first
video-studio productions variant-generate <production-id> --axes hook,opening_frame
video-studio productions variants <production-id>
video-studio productions variant-update <variant-id> --status published --outcome outcome.json
video-studio kits list
video-studio kits show ui-launch-film
```

The UI routes to public kit pages at `/kits/<format-key>` (proxied by the UI server). They list the format record, hook mechanics, variant axes, proof films and measured outcomes. A kit stays `pending` until a work/version tied to that `format_key` has an exact-version operator review with rating ≥ 9.5 and decision `publish_as_is` or `publishable`; derived format proof status is `proven` when that exists and `incubating` otherwise (`formats pick --proof proven` filters to proven records). Performance outcomes live on variants as measured records and aggregate at `GET /api/v1/outcomes`; nothing is fabricated.

## Technology adapters

```bash
video-studio adapters list --kind renderer
video-studio adapters show blender
```

Adapters live in `templates/video/adapters/*.json` (validated by `python3 tools/media-production/video_registry.py validate`) and are synced into `video-studio`. Each declares what it accepts, what it produces, whether it supports deterministic seeds, source-project export and render receipts, and its availability status.

## Storage

The scenario's runtime data lives outside the repo at the canonical storage data directory. On a default desktop profile this is `~/.vrooli/data/vrooli/video-studio/`. SQLite metadata and managed media share that root; the declaration lives in `.vrooli/service.json`.

### Commission a game film

Choose `minecraft` or `roblox` in the production brief. For example, from the repository checkout run

```bash
video-studio productions create --id river-crossing --title 'Can the flock cross before dark?' \
  --summary 'Show how a single missing bridge tile changes the route in a portrait short.' --game minecraft
video-studio quality prompt --production river-crossing
```

The API equivalent sets `guidance.game` on `POST /api/v1/productions`. Give the resulting prompt to the production agent. It includes the brief, review guidance and the scenario skill from [Minecraft](../skills/video-studio-minecraft/SKILL.md) or [Roblox](../skills/video-studio-roblox/SKILL.md) when the API can read the checkout. Otherwise it points to the file for the agent to open. Creating a brief does not start capture or publish anything.
