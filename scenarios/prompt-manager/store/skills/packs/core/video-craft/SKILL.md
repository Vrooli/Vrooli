---
name: "video-craft"
description: "Apply the data-driven film-folder, stem, caption/overlay, loudness and craft-floor contract for whatever edit/review route the film uses; routes and tools remain substitutable."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "craft", "film", "audio", "captions", "overlays", "quality"]
  icon: "sliders-horizontal"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "audio-tools", "asset-studio"]
    commands: ["python3 tools/media-production/film.py", "python3 tools/media-production/text_layers.py", "node packages/video-floors/bin/rules.mjs"]
  origin:
    kind: "authored"
---
## Practice focus: Video Craft Floors

Apply the data-driven film-folder, stem, caption/overlay, loudness and craft-floor contract for whatever edit/review route the film uses; routes and tools remain substitutable.

Read the format record before producing; formats are data in `templates/video/formats/` and generated type skills are `video-format-<id>`. Pick or show one with `python3 tools/media-production/video_registry.py pick|show`.

Video concerns are split into small capability records in `templates/video/capabilities/` with generated skills: `video-approaches`, `video-broll`, `video-capture`, `video-delivery`, `video-edit`, `video-music`, `video-prose`, `video-research`, `video-review`, `video-sourcing`, `video-styles`, `video-voice`. Read the capability skill that owns the concern and choose the route that fits the destination; those skills are decision guides, not method mandates. Override a seeded route with `video_capabilities.py plan --set capability=route` and add a route/adapter/approach/format record when a recurring need is missing.

### Production loop

1. Read the capability records for edit/review/delivery; apply the film-folder, stems, captions/overlays, loudness and floor contract from the data rather than from prose.
2. Create the film folder with `film.py init`, attach a silent picture master, and keep immutable source under `10_source` separate from derived audio/picture/text.
3. Choose a text kit from `templates/video/craft/text/kits.json`; compile captions/overlays with `text_layers.py` and use a second caption family on films over 30 seconds.
4. Keep dialogue, music and effects as separate `dia`/`mx`/`fx` stems; swap music or a voice stem with `film.py swap-*` so the picture stream is copied and untouched stems keep their hashes.
5. Read loudness/true-peak target from `templates/video/craft/audio/targets.json`; correct with one static gain and a true-peak limiter, then measure the delivered file.
6. Run `film.py lint` and `film.py check` / `node packages/video-floors/bin/rules.mjs evaluate`; read judgment prompts separately and let operator ratings outrank checks.

### Failure modes

- One baked final.mp4 where a caption or music change re-encodes picture
- Spaces or illegal characters in film folder names
- One caption family for a film over 30 seconds
- Linear overlay keys and text leaving the destination safe zone
- Loudness set by ear or a single-pass dynamic normalizer
- Untouched stems or the silent picture changing during an audio swap

### Where the evidence lives

- packages/video-floors/README.md
- templates/video/craft/README.md
- docs/research/video/corpora/video-production-craft/ADOPTION.md
- docs/research/video/corpora/video-production-craft/lists/07-mix-and-loudness.md
- docs/research/video/corpora/video-production-craft/lists/08-project-folder-and-naming.md
- docs/research/video/corpora/video-production-craft/lists/09-timelines-stems-and-rerender.md

### Format routing

- `product-launch` — Product Launch and Demo Films (13 formats)
- `social-ads` — Social Ads and Proof (5 formats)
- `explainer` — Explainers and Education (3 formats)
- `story` — Story and Entertainment Films (9 formats)
- `game-world` — Game-World Stories (3 formats)
- `direct-response` — Direct-Response and Faceless Channels (4 formats)
- `code-drawn` — Code-Drawn Style Films (1 formats)
- `longform-education` — Long-Form Education and Documentary (10 formats)

Keep this skill thin: add formats to the registry and executable steps to `tools/media-production/`; do not paste format records here.

### How to use this guidance (skills are launchpads, not ceilings)

These skills, formats, style records and seeded defaults are strong launchpads, never a ceiling on quality. The production records one guidance posture (see `templates/video/guidance/postures.json` and `templates/video/guidance/README.md`); `strict`, `adaptive` and `open` all keep the hard invariants below.

- **strict** — Strict recipe: Follow the selected skills, format, approach and tool recipes closely, working around friction without changing the route.
- **adaptive** — Adaptive: Use the skills, style card and defaults as the starting route, then adapt or replace a step when evidence shows something materially better.
- **open** — Open / surpass: Treat skills, formats and style cards as reference material and a launchpad; compose the strongest result you can and record the departures and craft decisions.

Hard invariants that never switch off:
- Every input (footage, music, voice, imagery, fonts) has recorded rights and provenance; never use unlicensed third-party material.
- Every delivered version is an exact immutable file with hash and receipts; operator ratings bind to that version only.
- Technical floors (format, loudness, safe zones, typography, captions, export) remain blocking in every posture.
- Claims must be supported by the brief or supplied evidence; AI-generated material is disclosed as the destination requires.
- No demo, sample, draft, mock, status or placeholder labels appear in audience-facing frames; provenance stays in the manifest.
- Operator review authority and publish decisions are never replaced by agent or self scores.

What this skill owns:
- The destination, audience promise, hard invariants, failure modes and evidence pointers.
- A strong starting route with honest limits and extension instructions, not a closed checklist.
What the agent/production owns:
- The concrete directing choices for this brief: structure, visual grammar, references, cuts, sound and rhythm.
- Replacing or extending a route when evidence shows a materially better path, and recording every departure and stronger alternative.

Record every departure from selected guidance in `guidance.deviations` (`note`, `why`, `owner`) with the stronger alternative you chose and why. The exact version's production snapshot pins posture, skills, directive and departures for review.

<!-- generated from templates/video/categories.json (video-craft) -->
