---
name: "video-style-hand-drawn-doodle"
description: "Code-drawn film style: Hand-Drawn Doodle Board. A thinking-out-loud board of hand-drawn ink doodles: imperfect lines, scribbles, arrows and stick figures that act out an idea at the speed the narrator thinks it."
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
    commands: ["python3 tools/media-production/video_registry.py styles show hand-drawn-doodle", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style hand-drawn-doodle", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Hand-Drawn Doodle Board (`hand-drawn-doodle`)

A thinking-out-loud board of hand-drawn ink doodles: imperfect lines, scribbles, arrows and stick figures that act out an idea at the speed the narrator thinks it.

Record: `templates/video/styles/catalog.json` (style `hand-drawn-doodle`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** A viewer feels they are figuring the idea out alongside the maker, which makes a hard idea feel approachable and alive.

### Category

`explainer` — Educational and Explainer Visual Worlds

### Fixed invariants

- Line work looks hand-drawn and slightly imperfect (seeded jitter), on a warm paper ground.
- Anything can become a character or a diagram; the drawing is the explanation, not decoration.
- The narrator's thinking is visible: questions, crossed-out attempts and arrows appear in sync with the voice.
- Two or three ink colours plus one accent highlighter; no gradients or photographic texture.

### Craft grammar

- **Palette:** paper `#f7f5ef`, ink `#141414`, accent `#e0472b`, highlight `#ffd23f`
- **Typography:** Hand-lettered uppercase titles for gags, tiny handwriting for labels; type is drawn, not a font.
- **Motion:** Line-by-line ink reveals, quick scribbles, morphing doodles and whip-pans for emphasis; timing follows the voice.
- **Camera:** Mostly a static board with occasional zoom to a detail or a whip across the page; the hand is implied.
- **Sound palette:** Sparse and playful: pencil-scratch SFX, one theme motif, minimal music that never fights the voice.
- **Native moves:** Ink line that draws itself on in the narrator's cadence; Doodle that morphs into a different object; Whip-pan or scribble that resets the board

### Code-drawn production route

SVG stroke-dashoffset handwriting with a deterministic seeded wobble, or stylized raster doodles; render via html-film without CSS transitions.

- Status: `incubating`
- Needs image generation: `true`
- Demo / proof note: No proof film yet; incubating. First proof target: a 4-minute science-animation-explainer or video-essay beat map.
- Renderer family: `html-film`

### Pitfalls

- Clean vector lines that kill the hand-drawn feel
- Too much text; the drawing should carry the idea
- Revealing a finished diagram instead of the thinking
- Music louder than the voice

### Sources

- templates/video/channels/minutephysics.json
- docs/research/video/corpora/video-story-and-formats/lists/02-viral-formats-by-lane.md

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

<!-- generated from templates/video/styles/catalog.json style hand-drawn-doodle -->
