---
name: "video-style-dark-keynote"
description: "Code-drawn film style: Dark Tech Keynote. Deep-charcoal stage, spotlight pools and floating interface fragments with restrained accent light and cinematic product-film pacing."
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
    commands: ["python3 tools/media-production/video_registry.py styles show dark-keynote", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style dark-keynote", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Dark Tech Keynote (`dark-keynote`)

Deep-charcoal stage, spotlight pools and floating interface fragments with restrained accent light and cinematic product-film pacing.

Record: `templates/video/styles/catalog.json` (style `dark-keynote`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** Calm, premium and focused: one object at a time on a dark stage, lit like a product reveal.

### Category

`screen-terminal` — Screens, Interfaces and Terminals

### Fixed invariants

- Near-black charcoal ground with one cool-white key light and at most one accent hue.
- Only one hero object/card per frame, large enough to read; generous negative space.
- Glass/panel edges are subtle; no neon overload, no cyberpunk clutter.
- Lighting and camera moves are smooth and expensive-feeling, never bouncy.

### Craft grammar

- **Palette:** charcoal `#0b0e13`, graphite `#171d26`, frost `#e9f0f7`, cool blue `#6ea8ff`, signal lime `#d7ff5f`
- **Typography:** Clean neo-grotesque sans with tight display headlines and disciplined small labels; sentence case, one accent word at most.
- **Motion:** Slow spotlight sweeps, layered panel parallax, one object morphing or gliding into focus, type rising by small offsets with blur clearing.
- **Camera:** Slow dolly/orbit around the hero object, rack focus between layers and smooth pull-backs to reveal context.
- **Sound palette:** Soft sub pulse, glassy pads, airy whooshes, precise UI clicks; ducked music under sparse voice.
- **Native moves:** A spotlight pool tightens into the shape of the next product objective; The hero card turns through 3D and its surface becomes the next scene

### Code-drawn production route

CSS 3D transforms/perspective cards, radial spotlight gradients, layered shadows and SVG/CSS type; animate only from window.__renderAt(t).

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Incubating: should pair with real product captures and wait for a current-build UI proof.
- Renderer family: `dark-keynote`

### Pitfalls

- Full desktop UI screenshots shrunk into an unreadable tiny window
- Neon cyberpunk colour clash
- Bouncy cartoon easing that breaks premium tone
- More than one competing hero object per frame

### Sources

- docs/research/video/code-drawn-film-styles-2026-12-16.md
- docs/research/video/external-skills-2026-12-16.md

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

<!-- generated from templates/video/styles/catalog.json style dark-keynote -->
