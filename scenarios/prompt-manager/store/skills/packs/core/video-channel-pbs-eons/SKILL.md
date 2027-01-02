---
name: "video-channel-pbs-eons"
description: "Reference channel decomposition: PBS Eons. Take the viewer deep into deep time with fossils, animation and a story of what really happened."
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
    commands: ["python3 tools/media-production/video_registry.py channels show pbs-eons", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: PBS Eons (`pbs-eons`)

Take the viewer deep into deep time with fossils, animation and a story of what really happened.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/pbs-eons.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@pbsEons
- Audience: Viewers who love natural history and want a rigorous but storytelling-led tour of the past.
- Typical runtime: 480-1500 s

**Use when:** Take the viewer deep into deep time with fossils, animation and a story of what really happened.

### How the channel works (decomposed)

- **Topic selection:** Pick a moment in the history of life with real evidence (a fossil, an extinction, an odd animal); favour narrative and controversy.
- **Narrative:** Open on the strange organism or event, follow the evidence in order, dramatise the scene with animation, then state what we still don't know.
- **Audio and voice:** Warm, curious narration over an atmospheric score; ambience matched to each era; host/interview where useful.
- **Visual grammar:** Fossil/field footage plus painterly 2D animation of extinct life; a consistent era palette; diagrams for phylogeny and time.
- **Pacing:** Documentary pace; scenes hold; animation dramatises rather than explains charts.
- **Packaging (titles / thumbnails / series):** Intriguing creature/event titles; thumbnails show a dramatic animated animal; a strong natural-history brand.

### Signature devices to remix

- Painterly dramatic reconstruction of extinct life
- A time/scale diagram that puts the moment in context
- Explicit 'what we don't know' beat
- Expert voice for contested points

### Do not copy

- Copying their reconstructions or palettes
- Presenting reconstruction as photographic fact
- Uncited fossil claims
- Dry chart-only explanations

### Routes in our own library that carry the mechanism

- Formats: `video-format-archive-documentary`
- Code-drawn styles: `colored-pencil`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `clip-harvest`, `ffmpeg`, `html-film`, `image-tools`, `audio-tools`

### Sources

- https://www.youtube.com/@pbsEons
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

<!-- generated from templates/video/channels/pbs-eons.json -->
