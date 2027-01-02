---
name: "video-style-one-bit-dither"
description: "Code-drawn film style: 1-bit Dither. Strict two-colour black-and-white pixel dithering with checkerboard/Bayer patterns, chunky bitmap shapes and raw lo-fi composition."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "style", "code-drawn", "screen-terminal"]
  icon: "palette"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py styles show one-bit-dither", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style one-bit-dither", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: 1-bit Dither (`one-bit-dither`)

Strict two-colour black-and-white pixel dithering with checkerboard/Bayer patterns, chunky bitmap shapes and raw lo-fi composition.

Record: `templates/video/styles/catalog.json` (style `one-bit-dither`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** A bold constraint makes the image feel graphic, honest and instantly distinctive.

### Category

`screen-terminal` — Screens, Interfaces and Terminals

### Fixed invariants

- Only black and one paper tone; all midtones are produced by ordered dither patterns, never grey fills.
- Chunky pixels are visible; no anti-aliased smooth edges.
- One strong silhouette or icon per frame with high black/white contrast.
- Motion is stepped and deliberate, with pattern shifts rather than smooth gradients.

### Craft grammar

- **Palette:** ink black `#111111`, paper white `#f4f1e8`
- **Typography:** Chunky bitmap or bold pixel-adjacent display type; short words only, aligned to a visible pixel/character grid.
- **Motion:** Sprite-like stepped moves, dither-pattern dissolves, hard black inversions and marching pixel bars.
- **Camera:** Locked pixel grid with occasional whole-frame inversion flashes and scaled sprite moves.
- **Sound palette:** Chip blips, crunchy bit-crushed percussion, short noise bursts and dry room silence.
- **Native moves:** A Bayer-dither dissolve turns one silhouette into the next; The entire frame inverts for one beat to reveal the hidden shape

### Code-drawn production route

Canvas at low internal resolution with imageSmoothingEnabled=false; quantize shapes to a Bayer 4x4/8x8 threshold in JS and upscale with nearest-neighbour.

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Incubating: proposed proof with a simple dither dissolve between two bold icons.
- Renderer family: `dither-1bit`

### Pitfalls

- Grey gradients sneaking in through CSS anti-aliasing
- Too much tiny detail that turns into noise
- Using the style for a long film without pacing variation
- Mixed fonts that break the pixel grid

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

<!-- generated from templates/video/styles/catalog.json style one-bit-dither -->
