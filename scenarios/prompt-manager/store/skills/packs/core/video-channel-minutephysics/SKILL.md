---
name: "video-channel-minutephysics"
description: "Reference channel decomposition: minutephysics. Think a physics idea out loud with the viewer, drawing it as fast as the thought arrives."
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
    commands: ["python3 tools/media-production/video_registry.py channels show minutephysics", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: minutephysics (`minutephysics`)

Think a physics idea out loud with the viewer, drawing it as fast as the thought arrives.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/minutephysics.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@minutephysics
- Audience: Curious viewers who want a fun, fast, hand-drawn take on a physics idea.
- Typical runtime: 90-600 s

**Use when:** Think a physics idea out loud with the viewer, drawing it as fast as the thought arrives.

### How the channel works (decomposed)

- **Topic selection:** Pick a physics intuition that can be drawn (an everyday object, a paradox, a units trick); favour the counterintuitive.
- **Narrative:** Think aloud: pose the question, draw the first guess, notice the problem, redraw, arrive at the idea. The failed attempts are part of the explanation.
- **Audio and voice:** Fast, conversational narration that carries the pacing; light playful music; pencil-scratch and whoosh SFX; the voice leads.
- **Visual grammar:** Hand-drawn ink doodles on a warm paper/white ground with a seeded wobble; two-three ink colours plus a highlighter; anything becomes a character.
- **Pacing:** Quick and punchy but clear; drawing reveals line-by-line in the narration's cadence; whip-pans reset the board.
- **Packaging (titles / thumbnails / series):** Question-led titles; thumbnails are a hand-drawn doodle; consistent doodle brand.

### Signature devices to remix

- Ink drawing that appears in the narrator's cadence
- A doodle that morphs into the next object
- A whip-pan/scribble board reset
- The wrong first guess drawn and corrected

### Do not copy

- Clean vector lines that kill the hand-drawn feel
- Copying a specific video's jokes or doodles
- Text-heavy boards
- Music louder than the voice

### Routes in our own library that carry the mechanism

- Formats: `video-format-science-animation-explainer`, `video-format-guided-lesson`
- Code-drawn styles: `hand-drawn-doodle`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `html-film`, `ffmpeg`, `image-tools`

### Sources

- https://www.youtube.com/@minutephysics
- templates/video/formats/science-animation-explainer.json
- templates/video/styles/catalog.json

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

<!-- generated from templates/video/channels/minutephysics.json -->
