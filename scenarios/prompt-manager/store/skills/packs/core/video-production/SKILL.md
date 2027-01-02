---
name: "video-production"
description: "Assemble a video production from independent capability choices (research, prose, capture, b-roll, voice, music, edit, approaches, review, delivery), pick a format/approach/design style through seeded data, and verify the exact export without locking into one tool or house method."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "production", "design", "craft", "format", "media"]
  icon: "video"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "prose-studio", "audio-tools", "asset-studio", "video-studio"]
    commands: ["python3 tools/media-production/video_capabilities.py plan", "python3 tools/media-production/video_capabilities.py show", "python3 tools/media-production/video_registry.py pick", "python3 tools/media-production/launch_director.py directions", "python3 tools/media-production/script_lint.py lint", "python3 tools/media-production/storyboard.py validate", "python3 tools/media-production/storyboard.py compile", "python3 tools/media-production/text_layers.py compile", "python3 tools/media-production/film.py check", "node packages/video-floors/bin/rules.mjs evaluate", "video-studio productions stage", "PYTHONPATH=scenarios/graphics-studio python3 -m poster_library pick"]
  origin:
    kind: "authored"
---
## Practice focus: Video Production

Assemble a video production from independent capability choices (research, prose, capture, b-roll, voice, music, edit, approaches, review, delivery), pick a format/approach/design style through seeded data, and verify the exact export without locking into one tool or house method.

Read the format record before producing; formats are data in `templates/video/formats/` and generated type skills are `video-format-<id>`. Pick or show one with `python3 tools/media-production/video_registry.py pick|show`.

Video concerns are split into small capability records in `templates/video/capabilities/` with generated skills: `video-approaches`, `video-broll`, `video-capture`, `video-delivery`, `video-edit`, `video-music`, `video-prose`, `video-research`, `video-review`, `video-sourcing`, `video-styles`, `video-voice`. Read the capability skill that owns the concern and choose the route that fits the destination; those skills are decision guides, not method mandates. Override a seeded route with `video_capabilities.py plan --set capability=route` and add a route/adapter/approach/format record when a recurring need is missing.

### Production loop

1. Resolve the destination: audience, offer/idea, channel, runtime, aspect, approved evidence and next action. Build a seeded, overridable production plan: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>`; override a route with `--set capability=route` only with a recorded reason.
2. Read `templates/video/capabilities/` and the matching capability skills (`video-research`, `video-prose`, `video-capture`, `video-broll`, `video-voice`, `video-music`, `video-edit`, `video-approaches`, `video-review`, `video-delivery`) before choosing methods. Routes are starting suggestions, not mandates; when a trusted tool or recurring idea is missing, add a route/adapter/approach/format record so later films reuse it.
3. Choose the format/approach separately from design style: use `video_registry.py pick|show` or `launch_director.py` seeded directions for launch work; default design style to the scenario's canonical tokens when present (report Brand Manager drift), fallback to seeded aesthetics. For flagship work compare three materially distinct full-runtime story treatments/directions; attach the chosen record as `artifact.launch_direction` at the format stage.
4. Shape story/script/hooks/prose through `video-story`/`video-prose` and Prose Studio; lint the script/package record (`script_lint.py`) and compile captions/overlays with `text_layers.py` using the craft kits/safe-zone/reading data. For any film over 15 s or any multi-shot intent, write a `vrooli.video.storyboard/v1` record (`storyboard.py new` scaffolds from the format + craft shot plan; fill timings, roles, visual kinds, joins, claims, package and disclosure), validate it (`storyboard.py validate`) and compile the animatic/captions (`storyboard.py compile`). Do not stop at one repeated card: enforce the runtime, shot count and visual-kind variety rules in `templates/video/craft/story/storyboard-rules.json`.
5. Use the capability routes that fit for capture, b-roll, voice and music (real product evidence; qualified inserts; narration/music only when the approach earns them; separate stems/word timings). Keep editable source and provenance, and substitute any qualified route rather than fighting a tool.
6. Choose the compositor/renderer from the approach and assets — HTML Film, HyperFrames, Remotion, Blender, Three.js, FFmpeg or another registered adapter/route — and render deterministically with receipts. Run storyboard/representative-frame checks, the route's relevant composition/layout audit, and `film.py lint|check`/video-floors; fix defects before declaring the film complete.
7. Review the exact export for comprehension, phone-width muted, sound-only, claims/disclosure and craft; attach reports to the Video Studio stages, keep the exact master in managed storage and promote selected bytes to Asset Studio. Publishing and external account actions remain operator-gated; packaging uses Graphics Studio poster archetypes/layouts.

### Failure modes

- Choosing a technology/approach first and forcing the story into it
- Following a capability skill as a mandatory method instead of choosing a fitting route
- Locking into one renderer or the seven-approach catalog instead of using or registering what fits
- Generic feature list or slideshow narration
- Copying a reference's surface instead of its mechanism
- Skipping phone-width, muted or sound-only review
- Leaving deliverables only in a temporary research/work folder
- Three directions that are only reskins of one look, or short excerpts passed off as complete story candidates

### Where the evidence lives

- templates/video/capabilities/
- templates/video/formats/
- templates/video/adapters/
- templates/video/categories.json
- templates/video/craft/
- packages/video-floors/README.md
- ~/.vrooli/research/library/video-production-craft/
- ~/.vrooli/research/library/video-story-and-formats/
- ~/.vrooli/research/library/marketing-creative/
- ~/.vrooli/research/library/design-intelligence/
- scenarios/graphics-studio/catalog/poster-archetypes.json
- templates/video/craft/story/storyboard-rules.json
- tools/media-production/storyboard.py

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

<!-- generated from templates/video/categories.json (video-production) -->
