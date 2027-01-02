---
name: "video-style-transit-map"
description: "Code-drawn film style: Transit Map. Clean schematic metro-map geometry with rounded route lines, evenly spaced stations, interchange rings and an animated route trace or train token."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "style", "code-drawn", "light-data"]
  icon: "palette"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py styles show transit-map", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style transit-map", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Transit Map (`transit-map`)

Clean schematic metro-map geometry with rounded route lines, evenly spaced stations, interchange rings and an animated route trace or train token.

Record: `templates/video/styles/catalog.json` (style `transit-map`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** A journey or process reads instantly as a clean path with clear stops and transfers.

### Category

`light-data` — Light, Lines, Data and Maps

### Fixed invariants

- Routes use only 45/90-degree schematic geometry with consistent stroke widths and rounded corners.
- Stations are simple ticks or circles; interchanges use clear double rings.
- One highlighted route is active; background routes stay muted so the journey is unmistakable.
- A small legend or station labels use consistent placement without clutter.

### Craft grammar

- **Palette:** map paper `#f7f4ec`, ink `#182126`, muted line `#aab4bb`, route red `#e5484d`, route blue `#2f6fed`, route green `#1a9e6b`
- **Typography:** Transit-style sans with bold station names and small disciplined labels; route numbers in roundels; no long text blocks.
- **Motion:** Active route draws station to station, a train/token slides along the line, stations pop as reached, transfers pulse once and labels reveal with each stop.
- **Camera:** Smooth map pan and zoom following the active token; tight framing on the current station and occasional pull-back to show network context.
- **Sound palette:** Station chimes, soft train rumble, clickety rhythm, clean tonal pad.
- **Native moves:** The active route folds up into a simplified loop that becomes the next concept's diagram; Transfer rings link two routes and the camera zooms through the interchange into the next scene

### Code-drawn production route

SVG polylines with rounded joins, station arrays from data, animated stroke-dashoffset path tracing and token transform along arc-length; use explicit station coordinates.

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Incubating: proposed proof for a process journey with 5 numbered stations.
- Renderer family: `transit-map`

### Pitfalls

- Diagonal spaghetti routes that break schematic clarity
- Too many labels overlapping
- Token moving off the line or ignoring stops
- No narrative reason for the map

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

<!-- generated from templates/video/styles/catalog.json style transit-map -->
