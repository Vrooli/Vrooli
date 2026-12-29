---
name: "video-style-flow-field"
description: "Code-drawn film style: Flow-Field Light Lines. Glowing particle trails and silky vector lines following a curl-noise flow field on a deep ground, revealing structure and motion in continuous space."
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
    commands: ["python3 tools/media-production/video_registry.py styles show flow-field", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style flow-field", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Flow-Field Light Lines (`flow-field`)

Glowing particle trails and silky vector lines following a curl-noise flow field on a deep ground, revealing structure and motion in continuous space.

Record: `templates/video/styles/catalog.json` (style `flow-field`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** Mesmerising, intelligent motion that makes invisible systems feel tangible.

### Category

`light-data` — Light, Lines, Data and Maps

### Fixed invariants

- Continuous smooth trails that visibly follow a shared field; no random confetti.
- Dark ground with luminous cool lines and one warm accent stream to mark the idea.
- A clear revealed structure (contour, word, object) emerges from the field rather than lines looping forever.
- Composition keeps a calm focal area and avoids cluttering the full frame with equal brightness.

### Craft grammar

- **Palette:** void `#050811`, ice cyan `#7be3ff`, electric blue `#4f7dff`, warm ember `#ff9a55`, mist `#c8d9ee`
- **Typography:** Sparse thin-to-medium geometric sans with wide spacing for titles, placed in a quiet area away from the brightest trails.
- **Motion:** Particles spawn, follow curl-noise streamlines and fade into trails; a sequence of attraction targets bends the flow into a shape; slow build and release.
- **Camera:** Canvas-wide drift and slow zoom into a dense region; no hard cuts unless the flow itself snaps to a new field.
- **Sound palette:** Airy granular pad, soft wind, glassy plucks on field changes, deep sub swell on reveal.
- **Native moves:** The flow field bends toward an invisible silhouette and traces its contour in light; All streams converge into a single bright line that draws the next title

### Code-drawn production route

Canvas 2D particle system seeded deterministically; compute curl-like flow from layered sin/cos fields or simplex noise, accumulate trail alpha and composite with 'lighter'; guide particles with target attractors to form shapes.

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Incubating: needs a proof with a seeded flow field forming a legible shape and controlled brightness.
- Renderer family: `flow-field`

### Pitfalls

- Pure random walks with no structure or focal reveal
- Over-bright bloom that washes out the frame
- No narrative shape beyond generic pretty lines
- Using Math.random without a deterministic seed so renders differ per frame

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

<!-- generated from templates/video/styles/catalog.json style flow-field -->
