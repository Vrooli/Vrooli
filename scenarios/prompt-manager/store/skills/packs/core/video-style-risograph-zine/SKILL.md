---
name: "video-style-risograph-zine"
description: "Code-drawn film style: Risograph Zine. Two-to-three spot-ink print energy with visible misregistration, coarse halftone grain, bold cut-paper collages and confident editorial type."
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
    commands: ["python3 tools/media-production/video_registry.py styles show risograph-zine", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style risograph-zine", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Risograph Zine (`risograph-zine`)

Two-to-three spot-ink print energy with visible misregistration, coarse halftone grain, bold cut-paper collages and confident editorial type.

Record: `templates/video/styles/catalog.json` (style `risograph-zine`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** Loud, tactile and immediate, like a poster pulled off a risograph by hand.

### Category

`paper-print` — Paper, Print and Illustration

### Fixed invariants

- Two or three spot inks only, printed with visible overprint and slight misregistration between plates.
- Halftone grain, paper tooth and ink dropout stay visible in every plate.
- One oversized graphic gesture or numeral per composition carries the hierarchy.
- Type is heavy, tight and unapologetic; supporting copy stays tiny only if it is not needed to read the message.

### Craft grammar

- **Palette:** fluorescent pink `#ff4f73`, riso blue `#1f5fbf`, sunflower `#ffc83d`, ink black `#18141a`, paper stock `#f5f0e4`
- **Typography:** Ultra-bold condensed or grotesque display type in solid ink or knock-out, with one accent line; numbers can become giant poster shapes.
- **Motion:** Snappy poster-like changes on a beat: ink plates slide into registration, halftone fields sweep, paper cut collages snap into place; hold long enough to read.
- **Camera:** Flat poster staging with occasional whole-frame jumps, punch-ins and short snap-zooms; no smooth cinematic drone.
- **Sound palette:** Dry paper taps, ink roller whoosh, punchy drums or claps, bright muted synth bass.
- **Native moves:** A second ink plate kisses the paper one beat late, snapping the image into focus; A giant numeral becomes the container for the next scene's picture

### Code-drawn production route

Compose in SVG/CSS with a pale stock ground, mix-blend-mode multiply colour plates, procedural halftone or grain via SVG feTurbulence/mask patterns, and deterministic plate offsets.

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Proposed proof: a typographic zine poster sequence about making loud ideas by hand.
- Renderer family: `risograph-print`

### Pitfalls

- Using clean digital colours without grain or misregistration
- More than three inks or a rainbow gradient
- Thin delicate typography that fights the poster energy
- Constant fast cuts with no readable hold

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

<!-- generated from templates/video/styles/catalog.json style risograph-zine -->
