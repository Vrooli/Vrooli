---
name: "video-style-swiss-motion"
description: "Code-drawn film style: Swiss Motion Graphics. International Typographic Style in motion: strict grid, asymmetric balance, one bold accent, oversized grotesque type, geometric bars and numbers that snap on a beat."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "style", "code-drawn", "graphic-type"]
  icon: "palette"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py styles show swiss-motion", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style swiss-motion", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Swiss Motion Graphics (`swiss-motion`)

International Typographic Style in motion: strict grid, asymmetric balance, one bold accent, oversized grotesque type, geometric bars and numbers that snap on a beat.

Record: `templates/video/styles/catalog.json` (style `swiss-motion`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** Sharp, confident and modern — every frame looks like a designed poster that moves.

### Category

`graphic-type` — Graphic Design and Typography

### Fixed invariants

- Visible grid discipline: elements align to strong columns, edges and baselines.
- One near-black ink, one warm paper ground and one signal accent colour only.
- Typographic hierarchy is extreme: one giant headline weight per frame, minimal supporting text.
- Geometric shapes are flat, hard-edged and purposeful; no gradients, glows or drop shadows.
- Motion uses decisive snaps, wipes and offset crops on a clear rhythm; no soft default fades.

### Craft grammar

- **Palette:** bone paper `#f1ece1`, ink black `#111214`, signal vermilion `#f04a2a`, cobalt `#1e4ed8`
- **Typography:** Tight neo-grotesque display in sentence or all-caps at huge scale, paired with small disciplined sans labels only where they carry meaning; use tabular numerals for counters.
- **Motion:** Bars, blocks and words enter with fast eased snaps and hard wipes on a beat; type changes weight or breaks across the grid; one held punchline frame per beat.
- **Camera:** Flat screen with occasional hard punch-ins and crop shifts on the grid; motion lives in composition changes rather than simulated camera drift.
- **Sound palette:** Tight kick/clap or click pattern, short tonal snaps on type hits, one low synth pulse; silence before the final lockup.
- **Native moves:** A giant numeral or word breaks into bars that become the next beat's layout; A solid accent block wipes across and becomes the ground of the next poster

### Code-drawn production route

Author with HTML/CSS transforms and SVG/CSS clip-path wipes driven by window.__renderAt(t); use CSS grid variables for the poster composition, a single display font (Archivo variable), and deterministic eased timing functions.

- Status: `active`
- Needs image generation: `false`
- Demo / proof note: Proof film Form Follows Frame (9:16, 12s) rendered from templates/video/code-film/examples/swiss-motion/index.html; see work code-swiss-one-idea in Video Studio (review pending).
- Renderer family: `swiss-grid`

### Pitfalls

- Using several accent colours or soft gradients
- Centering everything and losing asymmetric tension
- Animating with slow fades instead of decisive graphic moves
- Small decorative labels that add no information

### Sources

- docs/research/video/code-drawn-film-styles-2026-12-16.md
- packages/design-fonts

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

<!-- generated from templates/video/styles/catalog.json style swiss-motion -->
