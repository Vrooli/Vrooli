---
name: "video-style-colored-pencil"
description: "Code-drawn film style: Colored-Pencil Science Plate. Warm textured-paper notebook illustration with visible coloured-pencil hatching, hand-drawn diagram labels and gentle animated drawing-on."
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
    commands: ["python3 tools/media-production/video_registry.py styles show colored-pencil", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style colored-pencil", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Colored-Pencil Science Plate (`colored-pencil`)

Warm textured-paper notebook illustration with visible coloured-pencil hatching, hand-drawn diagram labels and gentle animated drawing-on.

Record: `templates/video/styles/catalog.json` (style `colored-pencil`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** Clear, curious and human, like a beautiful field notebook page that comes alive.

### Category

`paper-print` — Paper, Print and Illustration

### Fixed invariants

- Visible pencil hatching on warm textured paper; no flat clean fills or glossy gradients.
- A limited set of natural pencil colours on cream paper with graphite outlines.
- Labels look hand-lettered but remain large and legible; diagrams are accurate to the subject.
- Composition leaves open paper around the drawing, with one small red or blue accent note.

### Craft grammar

- **Palette:** cream paper `#f6f0df`, graphite `#3b3a36`, leaf green `#6a9a55`, sky blue `#5f8fb5`, ochre `#cc9a45`, berry red `#b94a48`
- **Typography:** Hand-lettered marker or humanist script-like sans for labels, with a clean handwritten headline; readable at phone width, no tiny footnotes.
- **Motion:** Pencil lines draw on, hatched colour fills sweep in, labels hand-write, one object turns or opens in simple cross-section motion.
- **Camera:** Gentle page pan and push-in across the notebook drawing, with breaks to a magnified detail.
- **Sound palette:** Soft graphite scratches, paper turns, warm acoustic plucks, light room tone.
- **Native moves:** A pencil line draws itself out of the page and becomes the axis of the next diagram; Hatching fills sweep across the page to reveal a cross-section of the subject

### Code-drawn production route

SVG with hand-drawn roughened paths, hatch pattern fills and grain filters, plus animation of stroke-dashoffset and mask wipes; avoid perfectly straight machine lines for drawn strokes.

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Incubating: needs a proof with hand-hatched illustration and accurate diagram labels.
- Renderer family: `colored-pencil`

### Pitfalls

- Clean vector shapes with no pencil texture or hatch
- Too much tiny label text
- Inaccurate diagrams presented as science
- Uniform wobble applied to everything so it looks like a filter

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

<!-- generated from templates/video/styles/catalog.json style colored-pencil -->
