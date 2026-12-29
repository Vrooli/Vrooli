---
name: "video-style-blueprint-teardown"
description: "Code-drawn film style: Blueprint Teardown. Cyanotype engineering-drawing aesthetic with precise white linework, drafting grids, exploded axonometric layers, dimension lines and measured callouts."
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
    commands: ["python3 tools/media-production/video_registry.py styles show blueprint-teardown", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style blueprint-teardown", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Blueprint Teardown (`blueprint-teardown`)

Cyanotype engineering-drawing aesthetic with precise white linework, drafting grids, exploded axonometric layers, dimension lines and measured callouts.

Record: `templates/video/styles/catalog.json` (style `blueprint-teardown`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** The viewer sees exactly how something is built and trusts the explanation.

### Category

`line-diagrams` — Line Diagrams and Technical Plates

### Fixed invariants

- Blueprint ground with a fine drafting grid, major/minor ticks and visible sheet border.
- Linework is thin, precise and white/cyan; filled values are reserved for one accent material or highlight.
- Every label connects to its object with a leader line or dimension bracket; nothing floats unexplained.
- Exploded layers share one projection axis and stay aligned by dashed registration lines.
- Measurements, numerals and labels are set in clean technical mono/sans with generous spacing.

### Craft grammar

- **Palette:** blueprint ground `#063356`, deep drafting blue `#04243d`, cyan line `#7fe3ff`, chalk white `#eefaff`, signal amber `#ffc857`
- **Typography:** Technical monospace for callouts and dimensions, a strong condensed or geometric sans for the large title; uppercase used only for real drawing labels inside the sheet.
- **Motion:** Objects are drawn stroke-by-stroke, layers slide apart along an exploded axis, dimension brackets extend to meet the object, callout lines snap in; one satisfying snap-together at the turning point.
- **Camera:** Slow schematic dolly across the sheet, punch-ins on one detail, and an exploded isometric lift; crisp snaps between drafting states.
- **Sound palette:** Drafting pencil scratches, ruler ticks, mechanical clicks, subtle low technical hum and a clean latch/snap on assembly.
- **Native moves:** All exploded layers reverse and snap into a single assembled object with a registration flash; A dimension line travels along the object and rewrites itself as the measurement changes

### Code-drawn production route

Draw an isometric/axonometric projection in Canvas or SVG using deterministic geometry helpers; layer thin strokes, dashed projection lines, hatch fills, and labels as HTML or canvas text; animate stroke reveal and layer offsets.

- Status: `active`
- Needs image generation: `false`
- Demo / proof note: Proof film Anatomy of a Ten-Second Film (16:9, 15s) rendered from templates/video/code-film/examples/blueprint-teardown/index.html; see work code-blueprint-anatomy in Video Studio (review pending).
- Renderer family: `blueprint-axonometric`

### Pitfalls

- Fake scribble lines and tilted photos instead of real measurable geometry
- Too many callouts with tiny type
- Exploded parts that do not align to a shared axis
- Breaking the drafting style with unrelated gradients or drop shadows

### Sources

- docs/research/video/code-drawn-film-styles-2026-12-16.md
- templates/video/craft/pipeline/stages.json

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

<!-- generated from templates/video/styles/catalog.json style blueprint-teardown -->
