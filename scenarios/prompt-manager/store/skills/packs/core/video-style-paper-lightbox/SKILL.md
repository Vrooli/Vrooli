---
name: "video-style-paper-lightbox"
description: "Code-drawn film style: Paper-Cut Lightbox. Layered cut-paper silhouettes lit from behind like a shadowbox theatre, with warm translucent glow, crisp scissor edges and slow parallax depth."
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
    commands: ["python3 tools/media-production/video_registry.py styles show paper-lightbox", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style paper-lightbox", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Paper-Cut Lightbox (`paper-lightbox`)

Layered cut-paper silhouettes lit from behind like a shadowbox theatre, with warm translucent glow, crisp scissor edges and slow parallax depth.

Record: `templates/video/styles/catalog.json` (style `paper-lightbox`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** A story that feels like a small handmade world waking up behind frosted glass.

### Category

`paper-print` — Paper, Print and Illustration

### Fixed invariants

- Every active element is a flat cut-paper layer with a visible edge and soft cast shadow onto the layer behind it.
- One warm internal light source motivates the palette; backgrounds stay in deep mineral teals or indigo so the light reads.
- Depth comes from stacked layers sliding at different speeds, never from blur or 3D shading.
- Composition keeps one clear silhouette subject per shot with generous layered negative space.
- Paper texture and subtle fibre grain remain visible on all layers.

### Craft grammar

- **Palette:** midnight teal `#0d2730`, deep indigo `#17213b`, sea glass `#2f6f6d`, warm amber `#ffc56e`, lamp gold `#ffe9b0`, paper cream `#f4ecd8`
- **Typography:** A warm humanist serif or bookish display face set in quiet, generous lines; titles are part of the paper world as cut letterforms with soft shadow, never a generic caption bar.
- **Motion:** Layered parallax drift, slow breathing light pulses and one decisive moving object crossing the light; everything eases like real paper under gentle air.
- **Camera:** Slow dolly-in and lateral glide with depth shifts between foreground, subject and background layers; hold after moves to let the light settle.
- **Sound palette:** Soft paper rustles, warm felt-piano or music-box notes, low airy pad, a small bell when the light turns.
- **Native moves:** A foreground paper cloud or wave folds down into a transition between scenes; The internal light ramps up and reveals a hidden cut-paper layer behind the silhouette

### Code-drawn production route

Build each scene as layered SVG path groups under a warm radial-gradient light and feTurbulence paper grain; animate layer transforms and opacity from window.__renderAt(t). Cast shadows via feDropShadow on each layer.

- Status: `active`
- Needs image generation: `false`
- Demo / proof note: Proof film The Keeper of Small Lights (9:16, 14s) rendered from templates/video/code-film/examples/paper-lightbox/index.html; see work code-paper-lightbox-keeper in Video Studio (review pending).
- Renderer family: `paper-layers`

### Pitfalls

- Using flat vector shapes without shadows, texture or a motivated light source
- Animating every layer at the same speed and flattening the depth
- Putting busy text over a high-contrast paper edge
- Turning the light into a neon cyber glow instead of warm translucent paper light

### Sources

- docs/research/video/code-drawn-film-styles-2026-12-16.md
- templates/design/aesthetics/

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

<!-- generated from templates/video/styles/catalog.json style paper-lightbox -->
