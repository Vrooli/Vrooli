---
name: "video-channel-computerphile"
description: "Reference channel decomposition: Computerphile. Explain how computing actually works with an expert at a board, one concept at a time."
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
    commands: ["python3 tools/media-production/video_registry.py channels show computerphile", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: Computerphile (`computerphile`)

Explain how computing actually works with an expert at a board, one concept at a time.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/computerphile.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@Computerphile
- Audience: Programmers and technically curious viewers who want the mechanism, not a tutorial.
- Typical runtime: 300-1200 s

**Use when:** Explain how computing actually works with an expert at a board, one concept at a time.

### How the channel works (decomposed)

- **Topic selection:** Pick a foundational computing idea (compression, hashing, networks, security) and get an academic to explain it; topics are chosen for depth over novelty.
- **Narrative:** A short framing question, then the expert builds the concept on paper/board, one layer at a time, with the presenter asking the viewer's questions.
- **Audio and voice:** Clean interview audio, room tone, a very quiet bed; the expert's voice leads; almost no SFX.
- **Visual grammar:** Shot face-on with paper and pen or a whiteboard; over-the-shoulder cut-ins on diagrams; minimal graphics; the diagram is hand-drawn live.
- **Pacing:** Calm and linear; holds on the diagram as it is built; cuts when the explanation moves.
- **Packaging (titles / thumbnails / series):** Plain concept titles; thumbnails show a face and a hand-drawn diagram; long-running interview format.

### Signature devices to remix

- Live hand-drawn diagram built during the explanation
- Presenter asks the naive question on the viewer's behalf
- Over-the-shoulder cut-in on the board
- Real expert, unscripted

### Do not copy

- Stock-footage montage standing in for the diagram
- Over-producing a genuinely simple explanation
- Copying a specific episode's topic or expert
- Cutting away before the diagram is complete

### Routes in our own library that carry the mechanism

- Formats: `video-format-desk-science-explainer`
- Code-drawn styles: `desk-object-demo`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `ffmpeg`, `device-studio`, `audio-tools`, `video-studio`

### Sources

- https://www.youtube.com/@Computerphile
- templates/video/formats/desk-science-explainer.json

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

<!-- generated from templates/video/channels/computerphile.json -->
