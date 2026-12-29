---
name: "video-channel-pbs-space-time"
description: "Reference channel decomposition: PBS Space Time. Take the viewer to the edge of physics with a chalkboard, real maths and honest speculation."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "channel", "educational"]
  icon: "youtube"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py channels show pbs-space-time", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: PBS Space Time (`pbs-space-time`)

Take the viewer to the edge of physics with a chalkboard, real maths and honest speculation.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/pbs-space-time.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@pbsspacetime
- Audience: Viewers who want the actual physics, including the equations, and can follow a long argument.
- Typical runtime: 600-1500 s

**Use when:** Take the viewer to the edge of physics with a chalkboard, real maths and honest speculation.

### How the channel works (decomposed)

- **Topic selection:** Pick a frontier physics idea or a misconception worth correcting; go deeper than the pop-science version.
- **Narrative:** Host frames the physics, writes the key equations on a board, works the reasoning, confronts the misconception (often the previous episode's), and states what remains open.
- **Audio and voice:** Host-led, thoughtful audio; minimal score; the maths and diagrams carry; long thoughtful pauses.
- **Visual grammar:** Chalkboard/tablet maths plus clean spacetime diagrams and some motion graphics; sober and dense; equations are real.
- **Pacing:** Long, dense beats (10-20 min); pace set by the argument; diagrams built on screen.
- **Packaging (titles / thumbnails / series):** Question/misconception titles; thumbnails show a spacetime diagram or the host; a named deep-dive show.

### Signature devices to remix

- Real equations written and worked on screen
- Confronting a common misconception
- Diagrams for spacetime/intuition
- Explicit statement of the open problem

### Do not copy

- Copying their derivations or board style
- Hand-waving the maths
- Uncited frontier claims
- Rushing a dense argument

### Routes in our own library that carry the mechanism

- Formats: `video-format-archive-documentary`, `video-format-math-visual-essay`
- Code-drawn styles: `manim-math`, `blueprint-teardown`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `clip-harvest`, `ffmpeg`, `manim`, `html-film`, `lean-proof`

### Sources

- https://www.youtube.com/@pbsspacetime
- templates/video/formats/archive-documentary.json

Thin generated skill: edit the channel record in `templates/video/channels/` or add a new one, then run `python3 tools/media-production/video_registry.py validate` and `sync-skills`. Do not edit generated SKILL.md by hand.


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

<!-- generated from templates/video/channels/pbs-space-time.json -->
