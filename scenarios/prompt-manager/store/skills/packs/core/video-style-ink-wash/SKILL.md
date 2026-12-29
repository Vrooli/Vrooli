---
name: "video-style-ink-wash"
description: "Code-drawn film style: Chinese Ink Wash. Monochrome sumi-e brushwork on rice paper: wet ink blooming into shapes, dry brush texture, breathing negative space and one restrained red seal."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "style", "code-drawn", "paper-print"]
  icon: "palette"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py styles show ink-wash", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style ink-wash", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Chinese Ink Wash (`ink-wash`)

Monochrome sumi-e brushwork on rice paper: wet ink blooming into shapes, dry brush texture, breathing negative space and one restrained red seal.

Record: `templates/video/styles/catalog.json` (style `ink-wash`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** A calm, confident, mysteriously alive image where every stroke feels hand-made.

### Category

`paper-print` — Paper, Print and Illustration

### Fixed invariants

- Ink is the main character: black-to-grey washes, dry-brush edges and visible bleed on rice paper.
- Generous empty paper carries as much meaning as painted areas; never fill the frame with noise.
- At most one vermilion accent (seal, sun or mark) per shot.
- Vertical brush rhythm and sweeping gestures feel calligraphic rather than mechanical.

### Craft grammar

- **Palette:** rice paper `#f2ead8`, wet ink `#121416`, diluted grey `#7d8588`, cinnabar seal `#b2352a`
- **Typography:** Brush-written or elegant high-contrast serif; sparse vertical or quiet horizontal lines with ample space, never dense blocks.
- **Motion:** Ink blooms and spreads along a path, dry strokes scratch in, birds or boats drift slowly across empty paper; motion follows brush pressure and breath.
- **Camera:** Gentle lateral handscroll pans, slow push-ins into an ink detail, and one reveal where a wash resolves from abstraction into a subject.
- **Sound palette:** Quiet room air, single guqin or plucked string notes, soft water drops, brush bristles on paper.
- **Native moves:** An abstract ink blot blooms and resolves into the next scene's mountain or bird; A dry brush stroke sweeps across and wipes the old scene into blank paper

### Code-drawn production route

Use SVG filters (feTurbulence displacement + blur + threshold masks) or Canvas procedural brush stamps along bezier paths with ink-bleed halos; animate stroke-dashoffset and mask reveal deterministically.

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Incubating: needs a brush-engine proof with real ink-bleed motion.
- Renderer family: `ink-brush`

### Pitfalls

- Hard geometric vector mountains that look like clip-art rather than ink
- Filling the frame instead of preserving paper
- Using many colours
- Fast western action cutting that breaks the meditative breath

### Sources

- docs/research/video/code-drawn-film-styles-2026-12-16.md

Thin generated skill: edit the style record or add a new one with `python3 tools/media-production/video_registry.py new-style <id>`, then run `validate` and `sync-skills`. Do not edit generated SKILL.md by hand. Treat other styles as references for grammar only; never copy a reference film's characters, story, shots, logos or protected assets.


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

<!-- generated from templates/video/styles/catalog.json style ink-wash -->
