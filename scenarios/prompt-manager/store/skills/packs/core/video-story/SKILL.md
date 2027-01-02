---
name: "video-story"
description: "Shape story structure, hooks, titles/packaging and the script/package record; route authored prose through video-prose/Prose Studio and lint the record without treating lint as a whole-film score."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "story", "hook", "script", "packaging", "storytelling"]
  icon: "book-open"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "prose-studio"]
    commands: ["python3 tools/media-production/video_ideation.py", "python3 tools/media-production/editorial.py --script-record", "python3 tools/media-production/script_lint.py", "python3 tools/media-production/video_registry.py", "node packages/video-floors/bin/rules.mjs"]
  origin:
    kind: "authored"
---
## Practice focus: Video Story, Hook and Packaging

Shape story structure, hooks, titles/packaging and the script/package record; route authored prose through video-prose/Prose Studio and lint the record without treating lint as a whole-film score.

Read the format record before producing; formats are data in `templates/video/formats/` and generated type skills are `video-format-<id>`. Pick or show one with `python3 tools/media-production/video_registry.py pick|show`.

Video concerns are split into small capability records in `templates/video/capabilities/` with generated skills: `video-approaches`, `video-broll`, `video-capture`, `video-delivery`, `video-edit`, `video-music`, `video-prose`, `video-research`, `video-review`, `video-sourcing`, `video-styles`, `video-voice`. Read the capability skill that owns the concern and choose the route that fits the destination; those skills are decision guides, not method mandates. Override a seeded route with `video_capabilities.py plan --set capability=route` and add a route/adapter/approach/format record when a recurring need is missing.

### Production loop

1. Write ten candidates per slot with `video_ideation.py new` and `video_ideation.py packet --lane <lane>`: seven bricks, concrete proof note (or honest no-lane-proof reason), six checks, demand stems, package and chosen hook.
2. Generate six hook candidates with `video_ideation.py hooks --subject ... --idea ...`, one per archetype, then choose the strongest contrast with a visual you can actually make.
3. Write three title candidates, one thumbnail concept and the expectation contract before production; validate the candidate with `video_ideation.py validate` and rank with `table`.
4. Compile a `vrooli.video.script/v1` record from the enriched brief with `editorial.py brief.json --script-record --out script.json`: format, runtime with basis, structure id, hook, beats with declared joins and ending payoff.
5. Run `script_lint.py lint`; repair hard failures, discuss warnings, then read the printed judgment prompts with a cold viewer. Keep thresholds in `packages/video-floors` and data in `templates/video`.

### Failure modes

- Greeting or topic-announcement opening that does not name the subject
- A run of `and then` beats with no turn or consequence
- No title/thumbnail/expectation contract before spending production hours
- A package promise the first minute does not show
- Treating a lint pass or AI judgment as an operator 10/10

### Where the evidence lives

- packages/video-floors/README.md
- docs/research/video/corpora/video-story-and-formats/lists/03-hooks.md
- docs/research/video/corpora/video-story-and-formats/lists/04-story-structure.md
- docs/research/video/corpora/video-story-and-formats/lists/07-titles-thumbnails-packaging.md
- docs/research/video/corpora/video-story-and-formats/ADOPTION.md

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

<!-- generated from templates/video/categories.json (video-story) -->
