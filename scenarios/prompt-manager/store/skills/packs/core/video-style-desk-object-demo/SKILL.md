---
name: "video-style-desk-object-demo"
description: "Code-drawn film style: Desk-Object Demonstration. Real objects on a real desk, filmed close: cards, counters, chalkboard math and handwriting, with the presenter's hands and voice showing one idea, unhurried."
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
    commands: ["python3 tools/media-production/video_registry.py styles show desk-object-demo", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style desk-object-demo", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Desk-Object Demonstration (`desk-object-demo`)

Real objects on a real desk, filmed close: cards, counters, chalkboard math and handwriting, with the presenter's hands and voice showing one idea, unhurried.

Record: `templates/video/styles/catalog.json` (style `desk-object-demo`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** A viewer trusts the idea because a real person is manipulating real objects to demonstrate it, with asides and mistakes left in.

### Category

`explainer` — Educational and Explainer Visual Worlds

### Fixed invariants

- The subject is a physical object or a hand-drawn mark on paper or board, captured in a real place.
- Hands and material are always visible; the core demonstration is never a pure computer graphic.
- A warm shallow-depth-of-field look (paper brown, chalk white, ink black) with one accent.
- The presenter talks to the object rather than to a script; mistakes and asides are kept.

### Craft grammar

- **Palette:** paper `#b98a55`, chalk `#f4f1e8`, ink `#1c1b18`, accent `#8c2f2b`
- **Typography:** Handwritten or chalk board math; an occasional lower-third name card only; no paragraph text.
- **Motion:** Real-time object handling, cut-in over-the-shoulder close-ups on the object, occasional top-down; the motion is the hand's, not the edit's.
- **Camera:** Locked-off main camera plus cut-ins to a macro top-down of the desk; focus pulls to the object; deliberately unhurried.
- **Sound palette:** Room tone, paper and card sounds, a soft music bed; the voice is the mix; minimal SFX.
- **Native moves:** Macro top-down cut-in on the manipulated object; Overhead reveal of a written calculation; Slow focus rack between the presenter and the object

### Code-drawn production route

Not code-drawn: requires real capture (device-studio or camera) or a high-fidelity photographic simulation. This record directs capture and editing, not SVG rendering.

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: No proof film yet; incubating. First proof target: a 6-10 minute desk-science-explainer.
- Renderer family: `capture`

### Pitfalls

- Replacing real objects with flat animation
- Processing the voice until the room disappears
- Fast ad-style pacing that removes the thinking
- Chalk or board math too small to read

### Sources

- templates/video/channels/numberphile.json
- templates/video/channels/computerphile.json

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

<!-- generated from templates/video/styles/catalog.json style desk-object-demo -->
