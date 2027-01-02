# Video capabilities

A video production is assembled from independent concerns, not one catch-all
skill or one renderer. Each file here is one `vrooli.video.capability/v1` record
describing a concern, the routes/tools that can satisfy it (with honest limits
and provenance), working methods that are strong defaults rather than laws, and
how to extend it. `video_registry.py sync-skills` generates one thin Prompt
Manager skill per record (`video-<id>`) from `capability-skill-template.md`.

## Capabilities

| Record | Skill | Concern |
|---|---|---|
| `research.json` | `video-research` | What the film should claim/prove; claims ledger, product brief, evidence gaps. |
| `sourcing.json` | `video-sourcing` | Find, capture and clear clips, archive footage, screenshots and evidence with provenance, licence notes and a rights decision per asset. |
| `prose.json` | `video-prose` | Authored words: script, narration, titles, on-screen copy, CTA. |
| `capture.json` | `video-capture` | Real product recordings, framing/presentation, demo world, capture safety/provenance. |
| `broll.json` | `video-broll` | Inserts, generated plates, 3D, graphics and owned/licensed media; medium honesty/licensing. |
| `voice.json` | `video-voice` | Spoken voice/narration, auditions, word-level timing, captions, ducking/stems. |
| `music.json` | `video-music` | Music/sound design/effects: brief, generation/reuse, audition, licensing, stems/mix. |
| `edit.json` | `video-edit` | Compositing/render routes, deterministic time, motion/type/transitions, assembly/receipts. |
| `approaches.json` | `video-approaches` | Format/approach/direction, scenario design tokens, seeded distinct full-story directions, open authoring. |
| `review.json` | `video-review` | Calibrated floors, comprehension/craft/listening review, claims/disclosure, exact-version operator review. |
| `delivery.json` | `video-delivery` | Film folder/manifests, Video Studio library/production ledger, Asset Studio bytes, posters, variants, operator-gated publishing. |

## Two axes plus capabilities

- **Design style** defaults to the scenario's canonical visual identity
  (`scenarios/<scenario>/ui/src/design-tokens.css` `--color-*`/`--font-*`
  contract; Aquila is the reference), then `.vrooli/styling.json`, then seeded
  aesthetics. A stale Brand Manager record must not silently override newer
  scenario tokens; report drift.
- **Approach** is a separate open catalog in `templates/video/launch/` plus
  per-file extensions in `templates/video/launch/approaches/`. Adapt/combine or
  scaffold a new approach with `launch_director.py new-approach`. Short look
  studies can compare visuals but cannot replace complete full-runtime story
  candidates for flagship directions.
- **Capabilities** choose the real tools/sources for each concern. A route is a
  suggestion with limits, not a mandate. If an available trusted tool fits the
  destination better, use it; if the need recurs, add the route (and adapter/
  format/approach record) so later productions reuse it. **Styles** is the
  capability for code-drawn visual grammars; it routes to the 17-style catalogue
  in `templates/video/styles/catalog.json` and the deterministic HTML Film
  composition contract in `templates/video/code-film/`.
- **Guidance postures** (`templates/video/guidance/postures.json`) travel with
  every capability, format, approach and style skill: `strict`, `adaptive`
  (default) and `open` tell an agent how much to follow the selected route
  while keeping the hard invariants and recording departures. The planner emits
  the same block and Video Studio pins it in production snapshots.

## Seeded, overridable planning

```bash
python3 tools/media-production/video_capabilities.py validate
python3 tools/media-production/video_capabilities.py list
python3 tools/media-production/video_capabilities.py show capture
python3 tools/media-production/video_capabilities.py plan --brief brief.json --seed 7 --out plan.json
python3 tools/media-production/video_capabilities.py plan --brief brief.json --seed 7 --set edit=remotion
```

A brief (`vrooli.video.brief/v1`) holds at least `objective`, `audience`,
`offer` (or `idea`) and `success_metric`, plus optional `title`, `category`,
`channel`, `aspect`, `runtime_seconds`, `scenario`, `profile`
(`teaser|flagship`), `style_mode` (`auto|scenario|rng`), `approach`, `format`,
`seed` and `overrides`.

The plan is deterministic for a seed. Capabilities with `selection.mode:
"seeded"` pick among their `starter_routes` (for example `edit` chooses between
HTML Film and HyperFrames by seed); `mode: "all"` capabilities are toolboxes
whose complementary routes are all listed and chosen by fit. Every route can be
overridden from the brief (`overrides`) or with `--set capability=route`. The
plan also includes scenario design-style extraction and, for launch work, seeded
approach directions projected to the full runtime.

Overrides and substitutions are legitimate: record the reason and update the
data when a new route/approach is worth keeping. The goal is configurable
variety and freedom to use the best tool, not hidden lock-in.

## Extension: records, validation, sync

- **Add a route:** edit a capability record or scaffold with
  `video_capabilities.py new-route <capability> <route> --owner ... --when ...`.
  Name the owner, real strengths, honest limits, qualification/source paths and
  commands. If the tool is a reusable technology, also add
  `templates/video/adapters/<id>.json` and reference its `adapter` id.
- **Add a capability:** `video_capabilities.py new-capability <id> --name ...`
  then fill the TODO fields.
- **Add an approach/format:** `launch_director.py new-approach` or
  `video_registry.py new-format`; the approach skill is generated from its data.
- **Sync skills:** `python3 tools/media-production/video_registry.py validate`
  and `sync-skills`. Generated skills are `video-<capability>`; editing a
  record and re-syncing is the normal change path, not editing generated SKILL.md.
- **Add a check:** put thresholds in `packages/video-floors` rules +
  calibration and point to the rule from the relevant craft tool/record. Do not
  paste numbers into skill prose.

## Ownership: where each piece lives

- **`templates/video/` (authored shared data)** — capabilities, formats,
  approaches, adapters, craft kits/data, marketing registries and pipeline stage
  definitions. Files stay usable without a running service (R4); they are the
  source of truth synced/generated into tools and skills.
- **`tools/media-production/` (deterministic local craft tools)** — capability
  planner (`video_capabilities.py`), registries (`video_registry.py`,
  `launch_director.py`), HTML compositor/audit (`html_film.py`), film folder and
  stems (`film.py`), text/captions (`text_layers.py`), script lint
  (`script_lint.py`), audio/narration/scene audio, plus relocated launch
  validators/gates under `tools/media-production/launch/`.
- **`packages/video-floors/` (executable checks)** — calibrated rules,
  detectors, planted calibration pairs and judgment prompts; consumers point
  here and never restate thresholds.
- **`scenarios/video-studio/` (durable video-domain state/workbench)** — canonical
  works/versions/media/locations/reviews, production stage ledger and gates,
  format/capability/adapter catalogue sync, kits/proof/outcomes and playback.
  It catalogs/orchestrates, not renders. Scenario schemas/services/skills sync
  from the files above.
- **Owning capability scenarios** — `browser-automation-studio` (browser
  capture), `device-studio`/`device-control` (device/scene/physical capture),
  `audio-tools` (voice/TTS/audio processing), `music-tools`/`music-library`
  (music generation/reuse), `prose-studio` (writing runs), `image-tools`/
  `asset-3d`/`blender`/`threejs`/`graphics-studio` (visual/B-roll/poster
  creation), `asset-studio` (byte/provenance/release authority), `brand-manager`
  (brand assets/record) and `content-desk`/`offer-desk`/`landing-page-business-suite`
  (claims/offer/approved copy). Their usage skills remain authoritative for
  their own commands; capability records state video-specific fit/limits and
  route to them.
- **`scenarios/prompt-manager/store/skills/packs/core/` (agent discoverability)** —
  generated `video-<capability>`, `video-launch-*`, `video-format-*`,
  category skills and the thin authored `launch-video` destination skill.
- **`docs/research/video/`** — research evidence and historical adoption notes;
  reference input, not runtime truth.

## Guidance postures and review ledger

Video Studio records an explicit guidance posture per production (`strict`, `adaptive` or `open`) in `config/quality.json`, with data-driven directive and prompt-template text, hard invariants, and per-finding root-cause/propagation rules. Skills and formats are launchpads, not ceilings: `open` directs the agent to treat guidance as reference material and exceed the best real work in the format while keeping rights, truth/claims, disclosure, technical floors, exact-version evidence and operator review authority intact. Record departures and stronger alternatives in `guidance.deviations` so the production snapshot stays honest.

Query the vocabulary and an exact version's supply chain (what was set vs seeded, posture, skills, deviations, selected stage artifacts, floor reports, reviews and unknowns):

```bash
video-studio quality config
video-studio quality prompt --posture open --format ui-launch-film
video-studio quality prompt --production <production-id> --json
video-studio review-queue
video-studio quality sync --scope project
video-studio quality snapshot <version-id>
```

Record structured facet feedback and let related work be flagged automatically:

```bash
video-studio quality add <version-id> "<finding>" --facet visuals --severity high \
  --root-cause style-data --shared-entity aesthetic:<id>
video-studio quality propagation <finding-id>
video-studio quality flags --status open
```

Blocker/high findings auto-flag related productions in review that share an anchor production feature; unresolved flags block the related review gate until resolved or dismissed. Propagate only with real shared-feature evidence, and never duplicate the same feedback across productions by hand.

