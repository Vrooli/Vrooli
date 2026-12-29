---
name: "video-style-pixel-rpg"
description: "Code-drawn film style: 16-bit Pixel RPG. Top-down or side-view 16-bit RPG scene with tile-based terrain, chunky sprites, dialogue box and warm adventure palette."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "style", "code-drawn", "games-miniature"]
  icon: "palette"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py styles show pixel-rpg", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style pixel-rpg", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: 16-bit Pixel RPG (`pixel-rpg`)

Top-down or side-view 16-bit RPG scene with tile-based terrain, chunky sprites, dialogue box and warm adventure palette.

Record: `templates/video/styles/catalog.json` (style `pixel-rpg`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** Tactile game nostalgia where a small character's movement tells the story.

### Category

`games-miniature` — Games and Miniature Worlds

### Fixed invariants

- Visible pixel grid with nearest-neighbour scaling and a limited 16-24 colour palette.
- Tile-based world with consistent perspective and readable sprite silhouettes.
- UI panels use chunky borders and bitmap-style text inside safe margins.
- Animation is stepped sprite frames (walk cycle, idle bob, chest open) rather than smooth vector tweens.

### Craft grammar

- **Palette:** night blue `#1b1f3b`, moss `#3d7a4b`, leaf `#7fbf5a`, warm wood `#b9793f`, lantern `#ffd166`, snow `#f4f1e8`
- **Typography:** Bold blocky pixel-style display and UI text, short lines, high contrast; dialogue windows hold 1-2 brief lines at a time.
- **Motion:** Stepped character walks, tile reveals, flickering lanterns, text typing and small screen shakes on a dramatic beat.
- **Camera:** Tile-aligned follow camera snapping or smoothly sliding between rooms with occasional zoom-in to a dialogue box.
- **Sound palette:** Chiptune arpeggios, square/triangle bass, soft footstep blips and a short save/confirm jingle.
- **Native moves:** The world scrolls sideways as a single tile-map reveal into a new area; A dialogue choice window appears and the selected action changes the world state

### Code-drawn production route

Canvas at low resolution (e.g. 320x180) scaled up with imageSmoothingEnabled=false; draw terrain from tile arrays, sprites from pixel matrices and UI in bitmap-like font; step animation frames from window.__renderAt(t).

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Incubating: needs an original tile map and sprite set.
- Renderer family: `pixel-tiles`

### Pitfalls

- Smooth vector shapes pretending to be pixel art
- Unreadable pixel fonts at small size
- Too many colours or muddy contrast
- Copying known game sprites, characters or level maps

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

<!-- generated from templates/video/styles/catalog.json style pixel-rpg -->
