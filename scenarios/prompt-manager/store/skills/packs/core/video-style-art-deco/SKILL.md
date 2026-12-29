---
name: "video-style-art-deco"
description: "Code-drawn film style: Art Deco. Symmetrical deco geometry in emerald, black and antique gold: fan rays, stepped frames, sunburst arches and elegant display type."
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
    commands: ["python3 tools/media-production/video_registry.py styles show art-deco", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style art-deco", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Art Deco (`art-deco`)

Symmetrical deco geometry in emerald, black and antique gold: fan rays, stepped frames, sunburst arches and elegant display type.

Record: `templates/video/styles/catalog.json` (style `art-deco`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** Luxurious, theatrical and precise, like a 1920s cinema title card.

### Category

`graphic-type` — Graphic Design and Typography

### Fixed invariants

- Strong symmetry around a central axis with stepped or arched frames.
- Emerald/deep green or midnight ground, black depth and restrained metallic gold linework.
- Fan rays, sunbursts and chevrons are drawn precisely, never sketchy.
- Display type is high-contrast, wide-tracked and framed as part of the architecture.

### Craft grammar

- **Palette:** emerald `#0d4a3a`, night `#0b1014`, antique gold `#d9b56d`, ivory `#f6eedb`
- **Typography:** Wide-tracked high-contrast display serif or deco geometric capitals for titles; minimal supporting type in disciplined small caps.
- **Motion:** Symmetrical fan rays unfold, frames slide open from center, gold lines draw on, type lifts into place with precise mechanical ease.
- **Camera:** Frontal symmetry with slow push-ins through an arch or a mirrored reveal; no handheld drift.
- **Sound palette:** Brushed snare or soft cymbal swells, plucked harp or pizzicato, warm brass pedal, room reverb.
- **Native moves:** A fan of rays opens like a stage curtain to reveal the next scene; A stepped frame shrinks inward and becomes a portal to the next shot

### Code-drawn production route

SVG symmetrical paths, radial fan arrays, gold stroke gradients and CSS/SVG transforms; build around a fixed central axis and animate line reveals and frame steps.

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Incubating: needs a proof with custom deco frame geometry and gold line reveals.
- Renderer family: `art-deco`

### Pitfalls

- Cluttered ornament with no central focal point
- Bright yellow instead of restrained antique gold
- Off-axis wobble or sloppy geometry
- Reading as generic vintage filter without structural symmetry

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

<!-- generated from templates/video/styles/catalog.json style art-deco -->
