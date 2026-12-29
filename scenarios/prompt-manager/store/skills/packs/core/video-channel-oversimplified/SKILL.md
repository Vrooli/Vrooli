---
name: "video-channel-oversimplified"
description: "Reference channel decomposition: OverSimplified. Retell a historical event as a funny, fast story of motives and mistakes, with an animated map."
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
    commands: ["python3 tools/media-production/video_registry.py channels show oversimplified", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: OverSimplified (`oversimplified`)

Retell a historical event as a funny, fast story of motives and mistakes, with an animated map.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/oversimplified.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@OverSimplified
- Audience: A broad entertainment-first audience who will happily learn history if it is a good story.
- Typical runtime: 480-1500 s

**Use when:** Retell a historical event as a funny, fast story of motives and mistakes, with an animated map.

### How the channel works (decomposed)

- **Topic selection:** Pick an event with real drama and one strange true detail; favour wars, revolutions and characters with strong motives.
- **Narrative:** Cast the event as a story: strange detail, the board (map and period), actors with wants, the turn, the aftermath and a dry joke. Comedy from irony, not from mangling facts.
- **Audio and voice:** Dry, funny narration with character voices; an original period-inflected score; SFX on map moves; no copyrighted music.
- **Visual grammar:** Simple animated maps and character staging in a period palette; the map is a live actor; comedy in timing; two-part format for big events.
- **Pacing:** Fast and joke-dense but the plot stays legible; map push-ins and token moves; hard cuts between chapters.
- **Packaging (titles / thumbnails / series):** Irreverent story titles naming the event; thumbnails are a dramatic, funny still with the map/characters; two-part releases for large events.

### Signature devices to remix

- Animated map that moves with the armies
- A cast given wants and reasons
- A dry joke on the historical irony
- Chaptered two-part structure

### Do not copy

- Copying their character style, jokes or scripts
- Comedy that mangles the facts
- Uncited contested interpretation as settled
- A date-by-date timeline with no story

### Routes in our own library that carry the mechanism

- Formats: `video-format-history-narrative-documentary`
- Code-drawn styles: `halftone-dossier`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `html-film`, `ffmpeg`, `image-tools`

### Sources

- https://www.youtube.com/@OverSimplified
- templates/video/formats/history-narrative-documentary.json
- docs/research/video/corpora/video-story-and-formats/lists/02-viral-formats-by-lane.md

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

<!-- generated from templates/video/channels/oversimplified.json -->
