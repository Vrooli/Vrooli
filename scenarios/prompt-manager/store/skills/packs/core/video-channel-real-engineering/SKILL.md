---
name: "video-channel-real-engineering"
description: "Reference channel decomposition: Real Engineering. Break down how a real machine or system works from first principles, honestly weighing the trade-offs."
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
    commands: ["python3 tools/media-production/video_registry.py channels show real-engineering", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: Real Engineering (`real-engineering`)

Break down how a real machine or system works from first principles, honestly weighing the trade-offs.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/real-engineering.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@RealEngineering
- Audience: Engineering-curious viewers who want the mechanism and the trade-offs, not a hype reel.
- Typical runtime: 480-1200 s

**Use when:** Break down how a real machine or system works from first principles, honestly weighing the trade-offs.

### How the channel works (decomposed)

- **Topic selection:** Pick a machine/system with a genuine engineering story and a hard physical constraint; favour things people think they understand.
- **Narrative:** State the hard problem, derive what physics allows, weigh the competing designs and the losing trade-offs, then tear down the chosen solution and its cost.
- **Audio and voice:** Measured host narration over a restrained score; the machine's own sound as texture; no hype.
- **Visual grammar:** Clean technical diagrams, exploded views, real photos/footage and simple animated derivations; blueprint discipline.
- **Pacing:** Methodical; diagrams build in the order the logic needs; no gratuitous camera moves.
- **Packaging (titles / thumbnails / series):** Problem-named titles; thumbnails show the machine and a call-out; a sober engineering brand.

### Signature devices to remix

- First-principles derivation before the design
- An exploded/cutaway view of the mechanism
- The losing trade-off shown honestly
- Cited performance figures

### Do not copy

- Hand-waving the physics
- Hype language over trade-offs
- Uncited performance numbers
- Copying their diagrams or scripts

### Routes in our own library that carry the mechanism

- Formats: `video-format-engineering-breakdown`
- Code-drawn styles: `blueprint-teardown`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `html-film`, `ffmpeg`, `blender`, `manim`

### Sources

- https://www.youtube.com/@RealEngineering
- templates/video/formats/engineering-breakdown.json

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

<!-- generated from templates/video/channels/real-engineering.json -->
