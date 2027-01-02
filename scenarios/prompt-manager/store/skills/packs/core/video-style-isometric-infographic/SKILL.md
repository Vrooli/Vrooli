---
name: "video-style-isometric-infographic"
description: "Code-drawn film style: Isometric Infographic. Warm flat isometric diagrams with tiny figures, simple machinery and a clear visual flow from left to right or bottom to top."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "style", "code-drawn", "line-diagrams"]
  icon: "palette"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py styles show isometric-infographic", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style isometric-infographic", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Isometric Infographic (`isometric-infographic`)

Warm flat isometric diagrams with tiny figures, simple machinery and a clear visual flow from left to right or bottom to top.

Record: `templates/video/styles/catalog.json` (style `isometric-infographic`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** A complicated process becomes a friendly little machine you can follow step by step.

### Category

`line-diagrams` — Line Diagrams and Technical Plates

### Fixed invariants

- Strict 2:1 or 30-degree isometric grid with consistent light from top-left.
- Flat material colours with minimal shading, no photorealism or texture noise.
- Tiny proportional people or tokens make scale legible without becoming characters.
- One continuous track or conveyor guides the eye through the process; each station changes state visibly.

### Craft grammar

- **Palette:** warm paper `#f8f2e6`, ink navy `#1d2d44`, coral `#ff6b57`, mint `#37b59a`, sun `#ffca55`, slate `#73839a`
- **Typography:** Friendly geometric sans with medium-bold station labels; large step numbers, short verb labels, never paragraphs on the isometric plane.
- **Motion:** Tokens travel along the path station to station; machine parts rotate or lift with mechanical cause and effect; camera pans or zooms smoothly to follow the active station.
- **Camera:** 2.5D isometric camera pans, slow zoom-ins on one station and lateral tracking with the moving token.
- **Sound palette:** Soft mechanical clacks, marimba/mallet notes, light conveyor ticks and friendly confirmation chimes.
- **Native moves:** A station folds up from the ground plane as the token arrives; The whole isometric factory zooms out to reveal it as one tile in a larger system

### Code-drawn production route

Use SVG/Canvas isometric transform helpers (project x,y,z), flat polygon facets, simple animated machines and path-following tokens; keep all colors in data tokens.

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Incubating: proposed proof of a tiny film-production pipeline with tokens moving station to station.
- Renderer family: `isometric-infographic`

### Pitfalls

- Inconsistent isometric angles between objects
- Unreadable tiny labels floating off-plane
- Too many simultaneous moving parts
- Over-rendered shadows that break the flat diagram style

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

<!-- generated from templates/video/styles/catalog.json style isometric-infographic -->
