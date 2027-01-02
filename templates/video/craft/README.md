# Video craft data

The data-driven craft rules behind the video checks. Tools read these files; skills point at them and do not restate numbers.

```
templates/video/craft/
  text/
    safe-zones.json          platform envelope + UK broadcast safe areas (estimate/spec labels)
    reading.json             reading speed, line limits, minimum hold, gap rule, variety rule
    caption-families.json    18 caption families with class, placement, reveal, max chars/lines
    overlay-roles.json       22 on-screen text roles and their zones/reveals
    reveals.json             entry/exit reveal bank (property, unit, duration, ease)
    kits.json                named kits pairing caption family + hook lockup + roles + reveals
  audio/
    targets.json             one loudness/true-peak row per destination (ship/spec labels)
    mix.json                 master format, voice chain, ducking, limiter defaults
    voice.json               words-per-minute bands and voice quality rules
  film/
    folder.json              reference tree, legal charset, naming patterns, stem tokens
    stems.json               stem roles, required roles, null-sum residual tolerance
  pipeline/
    stages.json              9 production stages with required dot-paths, gate text, outputs and executable gate checks
    variant-axes.json        7 one-axis marketing variant axes with validated values
    style-dimensions.json    orthogonal story devices, palette systems, type treatments, motion languages and sound palettes
  story/
    lane-formats.json        35 viral format cards by lane (premise, length, devices, copy-failure, examples)
    structures.json          8 story structures with beat templates
    storyboard-rules.json    multi-shot storyboard rules: runtime, shot count/duration, roles, visual variety, voice pace, claim evidence, packaging
  3d/
    staging.json             camera, light, world and ground recipes for staged 3D asset preview/scene renders
  reference/
    sources.json             provenance/licence of the public craft kits distilled into priors
    motion.json              measured duration/ease/stagger/overshoot/hold priors + physics families
    shots.json               camera families, shot cards and 12 join recipes + review rules
    ui-motion.json           real-UI capture rules, interaction timing table and camera language
    sound.json               sound-design palettes and direction recipes
    type-layout.json         type scale, placement zones, ink budget, banned page-chrome and copy tells
```

Marketing records live beside the format registry:

```
templates/video/marketing/
  hooks.json                6 hook archetypes, templates, mechanisms and directional priors
  ad-formats.json           complete 113-format ad library with family/medium/funnel/evidence/policy notes
templates/video/adapters/
  <id>.json                 16 technology adapters (compositor/renderer/capture/game/script/audio/asset/library)
```

Consumers:

- `packages/video-floors/bin/rules.mjs` loads this data and executes calibrated checks.
- `tools/media-production/film.py` uses `film/` data for folder initialization, manifests, stems, swaps and checks.
- `tools/media-production/text_layers.py` compiles captions/overlays with `text/` data and a kit.
- `tools/media-production/video_ideation.py` validates candidate records (seven bricks, proof note, six checks, package, demand stems, shortlist), generates lane packets and six-archetype hook sets, and ranks candidates.
- `tools/media-production/editorial.py brief.json --script-record` emits `vrooli.media.script/v1` records with required format/runtime/hook/structure/joins/package; `script_lint.py` evaluates script/package rules via `video-floors`.
- `tools/media-production/video_craft.py` validates `reference/`, lists/shows entries and compiles a seeded starting shot plan from any format record (`video_craft.py plan --format <id> --seed <n> --json`). The plan is a launchpad; replace/combine shots and joins freely and record stronger departures in the production.
- `tools/media-production/storyboard.py` validates multi-shot storyboards against `story/storyboard-rules.json`, scaffolds a storyboard from a format + craft plan, and compiles an animated animatic, shot list, and captions (`storyboard.py new|validate|compile`).
- `tools/asset-3d/asset3d.py` consumes `3d/staging.json` for preview renders and staged Blender scenes, and reads routes/styles/targets from `packages/asset-3d/`.
- `scenarios/video-studio/` syncs `pipeline/`, `text/kits.json` and `marketing/` registries with `video-studio registries sync --dir templates/video`, then uses them for production stage gates (including report/floor/exact-version review checks), seeded three-direction style cards, variants, outcome ledger and kit pages.
- `templates/video/formats/*.json` records reference the same aesthetic ids and technologies.

To change a threshold or add a caption family/kit/role, edit the JSON here (or the rule in `packages/video-floors/catalog/rules/`), then run `node packages/video-floors/bin/rules.mjs validate` and the media-production tests.
