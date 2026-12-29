---
name: "video-style-manim-math"
description: "Code-drawn film style: Mathematical Manim Stage. A dark mathematical stage where thin luminous strokes, coordinate systems and typeset formulae grow and transform so an idea is seen before it is named."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "style", "code-drawn", "explainer"]
  icon: "palette"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py styles show manim-math", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style manim-math", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Mathematical Manim Stage (`manim-math`)

A dark mathematical stage where thin luminous strokes, coordinate systems and typeset formulae grow and transform so an idea is seen before it is named.

Record: `templates/video/styles/catalog.json` (style `manim-math`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** A viewer watches the structure of an idea move under their eyes and trusts the derivation because every step is continuous.

### Category

`explainer` — Educational and Explainer Visual Worlds

### Fixed invariants

- A near-black ground holds all attention; no headers, footers, section labels or slide numbers ever appear.
- Math is set as real typeset formulae (LaTeX/Typst), never baked images or screenshots, and every glyph position is derived per frame.
- Every visual change is a continuous transformation of the previous state (a linear map, a morph, a camera move); nothing cuts in from nowhere.
- Narration names the idea only after the picture has shown it, and colour carries one fixed meaning for the whole film.
- One concept per shot; the camera frames the object of thought, not a slide.

### Craft grammar

- **Palette:** stage `#0e1116`, ink `#e8e6df`, blue-1 `#58c4dd`, green-1 `#83c167`, yellow-1 `#ffff00`
- **Typography:** Typeset math in a CMU/serif-like face at generous size; spoken captions are optional and off by default when the narration carries; labels belong to the diagram, not a caption bar.
- **Motion:** Grow-on, transform, morph and trace: objects scale from a point, vectors stretch under a matrix, graphs sweep as a parameter changes; slow-in/slow-out eases; holds let a result land before the next move.
- **Camera:** Planar and top-down by default with asserted continuity; the camera moves only to reveal scale or a new region, never for decoration.
- **Sound palette:** Quiet and precise: a low music bed under a calm spoken voice, soft whooshes on transforms, no meme SFX; silence carries the reveal.
- **Native moves:** Continuous linear-map morph of a grid or plane; Graph that sweeps as a parameter is dragged; Value/vector that grows from a point tracked to narration

### Code-drawn production route

Manim (Python) scene graph with ValueTracker-driven updates and LaTeX/Typst; deterministic seed, render to frames, encode with FFmpeg. SVG/HTML is a fallback only for simple static diagrams.

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: No proof film yet; incubating. First proof target: a 4-6 minute math-visual-essay in the math-video kit with Lean-checked lemmas.
- Renderer family: `manim`

### Pitfalls

- Baking math as images so steps cannot transform
- Leaving section labels like '01/HOOK' or slide numbers on screen
- Cutting between static states instead of transforming
- Overusing camera movement or colour without one fixed meaning

### Sources

- templates/video/channels/3blue1brown.json
- docs/research/video/corpora/video-production-craft/lists/16-explainer-motion-design.md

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

<!-- generated from templates/video/styles/catalog.json style manim-math -->
