---
name: "video-style-flat-vector-explainer"
description: "Code-drawn film style: Flat-Vector Explainer World. Soft flat-vector scenes in deep saturated colour: characters, birds and objects drawn as clean rounded shapes that act out one idea with hand-paced motion and layered parallax."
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
    commands: ["python3 tools/media-production/video_registry.py styles show flat-vector-explainer", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style flat-vector-explainer", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Flat-Vector Explainer World (`flat-vector-explainer`)

Soft flat-vector scenes in deep saturated colour: characters, birds and objects drawn as clean rounded shapes that act out one idea with hand-paced motion and layered parallax.

Record: `templates/video/styles/catalog.json` (style `flat-vector-explainer`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** A viewer feels a large abstract idea made humane and slightly wondrous, carried by objects and characters rather than charts.

### Category

`explainer` — Educational and Explainer Visual Worlds

### Fixed invariants

- Flat vector shapes with rounded corners and no outlines; depth comes from layered parallax and a soft vignette, never 3D shading.
- A deep saturated palette on a dark ground; exactly one accent colour marks the thing being explained.
- Every scene is a stage with foreground, midground and background plates moving at different speeds.
- Characters are simple readable silhouettes with clear gaze; motion is hand-paced, never uniform.
- One drawn metaphor per beat, extended across the beat; never a bullet list or a slide.

### Craft grammar

- **Palette:** deep-navy `#0b2239`, coral `#e5504d`, duck `#f6c445`, cream `#f4efe6`, teal `#2a9d8f`
- **Typography:** Bold rounded sans for the rare on-screen word; the metaphor carries meaning; captions optional and unobtrusive.
- **Motion:** Hand-paced entrances with slight overshoot, character pops, continuous parallax drift and layered reveals; holds run longer than ad pacing.
- **Camera:** Slow push-ins and parallax pans across the illustrated stage; the camera creates wonder, not cuts, with occasional hard cuts between distinct scenes.
- **Sound palette:** Cinematic and warm: felt/pad music under a friendly narrator, subtle whooshes for arrivals, one tonal sting on the bittersweet turn.
- **Native moves:** Multi-plane parallax pan across a scene; Character or object pops in with overshoot and settles; One flat shape morphs into the next metaphor

### Code-drawn production route

Layered SVG/Canvas flat shapes animated in the html-film compositor with data-seeded motion, or an After Effects-equivalent route; no photographic textures.

- Status: `incubating`
- Needs image generation: `true`
- Demo / proof note: No proof film yet; incubating. First proof target: a 5-8 minute science-animation-explainer in the science-explainer kit.
- Renderer family: `flat-vector`

### Pitfalls

- 3D shading or photoreal texture that breaks the flat-vector world
- Uniform corporate motion instead of hand-paced character acting
- Bullet lists and slide layouts instead of a drawn metaphor
- A palette with many competing accent colours

### Sources

- templates/video/channels/kurzgesagt.json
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

<!-- generated from templates/video/styles/catalog.json style flat-vector-explainer -->
