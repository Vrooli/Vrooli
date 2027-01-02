---
name: "video-channel-everyday-astronaut"
description: "Reference channel decomposition: Everyday Astronaut. Follow a real space mission or rocket in depth using the actual public-domain footage and the mission's own telemetry."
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
    commands: ["python3 tools/media-production/video_registry.py channels show everyday-astronaut", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: Everyday Astronaut (`everyday-astronaut`)

Follow a real space mission or rocket in depth using the actual public-domain footage and the mission's own telemetry.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/everyday-astronaut.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@EverydayAstronaut
- Audience: Space enthusiasts who want the engineering detail and the real timeline, not a highlight reel.
- Typical runtime: 600-2400 s

**Use when:** Follow a real space mission or rocket in depth using the actual public-domain footage and the mission's own telemetry.

### How the channel works (decomposed)

- **Topic selection:** Pick a mission, launch or vehicle with abundant public-domain footage and telemetry; go deep on one mission rather than broad.
- **Narrative:** Follow the real timeline: what happened, the footage that shows it, the engineering that explains it, and what we still don't know; long, patient, host-led.
- **Audio and voice:** Host narration over the real mission audio (public-domain NASA/agency audio), a restrained score; capsule audio and mission loops as texture.
- **Visual grammar:** Real public-domain agency footage and stills as the spine, plus clean diagrams and 3D; the actual launch/descent footage is shown in full frame, not as a picture-in-picture slide.
- **Pacing:** Patience and depth; holds on the real footage; diagrams explain what the footage cannot; no slide-in-video/PowerPoint feel.
- **Packaging (titles / thumbnails / series):** Mission/vehicle titles; thumbnails show the vehicle or the footage; long-form deep dives with named series.

### Signature devices to remix

- Real agency footage shown full-frame
- Timeline tied to mission telemetry/audio
- Clean diagrams for the mechanism
- Explicit 'what we don't know' about the mission

### Do not copy

- Unattributed or non-public-domain footage
- Picture-in-picture slide layouts over key footage
- Copying their scripts or host
- Hype over the real engineering

### Routes in our own library that carry the mechanism

- Formats: `video-format-archive-documentary`, `video-format-engineering-breakdown`
- Code-drawn styles: `blueprint-teardown`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `clip-harvest`, `ffmpeg`, `html-film`, `audio-tools`, `video-studio`

### Sources

- https://www.youtube.com/@EverydayAstronaut
- templates/video/formats/archive-documentary.json
- templates/video/capabilities/sourcing.json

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

<!-- generated from templates/video/channels/everyday-astronaut.json -->
