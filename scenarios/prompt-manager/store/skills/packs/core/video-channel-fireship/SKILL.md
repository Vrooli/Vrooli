---
name: "video-channel-fireship"
description: "Reference channel decomposition: Fireship. Teach a developer the shape of a technology in a few dense, funny minutes and name the gotcha."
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
    commands: ["python3 tools/media-production/video_registry.py channels show fireship", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: Fireship (`fireship`)

Teach a developer the shape of a technology in a few dense, funny minutes and name the gotcha.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/fireship.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@Fireship
- Audience: Developers who want a fast, high-signal mental model they can act on immediately.
- Typical runtime: 180-600 s

**Use when:** Teach a developer the shape of a technology in a few dense, funny minutes and name the gotcha.

### How the channel works (decomposed)

- **Topic selection:** Pick a new or misunderstood developer technology; find the three things that matter and the trade-off nobody mentions.
- **Narrative:** Hard hook, define the thing in one line, three fast points each shown in code/UI, the gotcha, then a one-line verdict.
- **Audio and voice:** Fast, clear host narration; a driving bed or none; keyboard/terminal SFX; the voice is dense and the mix tight.
- **Visual grammar:** Screen-native: code editors, terminals, UI, bold type, fast motion graphics; dark editor look; high density, one idea per beat.
- **Pacing:** Very fast; hard cuts on syllables; motion punctuates; still comprehensible muted because of on-screen text.
- **Packaging (titles / thumbnails / series):** Curiosity/contrarian titles; thumbnails are a bold, meme-aware frame with the host or technology; short-form and long-form.

### Signature devices to remix

- Dense on-screen code that actually runs
- Three things that matter, one gotcha
- Hard cuts timed to syllables
- A one-line verdict

### Do not copy

- Copying their meme clips, host likeness or jokes
- Showing code that does not run
- Vibes with no mental model
- Using their brand as our identity

### Routes in our own library that carry the mechanism

- Formats: `video-format-tech-explainer-short`
- Code-drawn styles: `crt-ascii`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `html-film`, `ffmpeg`, `clip-harvest`

### Sources

- https://www.youtube.com/@Fireship
- templates/video/formats/tech-explainer-short.json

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

<!-- generated from templates/video/channels/fireship.json -->
