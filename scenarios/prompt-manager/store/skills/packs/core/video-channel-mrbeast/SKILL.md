---
name: "video-channel-mrbeast"
description: "Reference channel decomposition: MrBeast. Design a spectacle around one impossible goal and make the stakes and the payoff unmistakable."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "channel", "entertainment"]
  icon: "youtube"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py channels show mrbeast", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: MrBeast (`mrbeast`)

Design a spectacle around one impossible goal and make the stakes and the payoff unmistakable.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/mrbeast.json`
- Kind: `entertainment`
- Reference: https://www.youtube.com/@MrBeast
- Audience: A mass, all-ages entertainment audience who watch for scale, stakes and a satisfying result.
- Typical runtime: 600-2400 s

**Use when:** Design a spectacle around one impossible goal and make the stakes and the payoff unmistakable.

### How the channel works (decomposed)

- **Topic selection:** Start from a title-and-thumbnail idea that promises an impossible, quantifiable outcome; test the idea before filming.
- **Narrative:** State the impossible goal, show the rules and the stakes in the first minute, escalate with a complication, then deliver the payoff; the first minute must deliver what the title promised.
- **Audio and voice:** High-energy host audio, story-driven; music drives emotion; big SFX; frequent sound design on reveals and stakes.
- **Visual grammar:** Cinematic scale (drones, huge sets, many cameras), bold graphics for counts/stakes, dramatic thumbnails; the spectacle is the picture.
- **Pacing:** Fast with deliberate hold on emotional beats; a new element every few seconds early; payoff held.
- **Packaging (titles / thumbnails / series):** Title and thumbnail are designed together first and tested; enormous bold thumbnails with a face and a dramatic scene; recurring formats.

### Signature devices to remix

- The first minute pays off the title
- Visible stakes/counter throughout
- A designed complication mid-film
- Character/story editors capturing emotion

### Do not copy

- Copying their challenges, sets, branding or thumbnails
- Clickbait the film does not pay off
- Retention tricks over substance
- Using a real person's likeness without consent

### Routes in our own library that carry the mechanism

- Formats: `video-format-video-essay`, `video-format-archive-documentary`
- Code-drawn styles: `lowpoly-island`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `clip-harvest`, `ffmpeg`, `html-film`

### Sources

- https://www.youtube.com/@MrBeast
- docs/research/video/corpora/video-story-and-formats/lists/07-titles-thumbnails-packaging.md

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

<!-- generated from templates/video/channels/mrbeast.json -->
