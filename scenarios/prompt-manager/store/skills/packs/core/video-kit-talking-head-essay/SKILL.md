---
name: "video-kit-talking-head-essay"
description: "Production kit: Talking-Head / Avatar Essay Kit. Produce a presenter-led essay film when no real presenter footage is available, without pretending a synthetic presenter is real."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "kit", "educational"]
  icon: "boxes"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py kits show talking-head-essay", "python3 tools/media-production/video_capabilities.py plan", "video-studio productions create"]
  origin:
    kind: "authored"
---
## Production kit: Talking-Head / Avatar Essay Kit (`talking-head-essay`)

Produce a presenter-led essay film when no real presenter footage is available, without pretending a synthetic presenter is real.

A **production kit** is the working environment for a class of film: the technology adapters, formats, code-drawn styles, capabilities and tools that a producer needs, plus the research that grounds the class. Choose a kit at commission time, then make the normal capability/format/style decisions inside it. A kit is a launchpad, not a ceiling: substitute any qualified route and add a record when a recurring need is missing.

- Record: `templates/video/kits/talking-head-essay.json`
- Kind: `educational`
- Audience / destination: Viewers who want a person to make an argument to them.
- Objective: A thesis-driven film with a presenter, real evidence and on-screen citations.
- Typical runtime: 300-1500 s

**Use when:** Produce a presenter-led essay film when no real presenter footage is available, without pretending a synthetic presenter is real.

### Environment (what the kit puts in front of the producer)

- **Technology adapters:** `ai-avatar`, `ffmpeg`, `audio-tools`, `clip-harvest`, `html-film`
- **Formats:** `video-format-video-essay`, `video-format-founder-to-camera`, `video-format-live-action-story`
- **Code-drawn styles:** `dark-keynote`
- **Capabilities:** `research`, `sourcing`, `prose`, `capture`, `voice`, `edit`, `review`, `delivery`
- **Tools / entrypoints:** - python3 tools/media-production/narration.py
- ffmpeg -i presenter.mp4 -i screen.mp4 -filter_complex overlay out.mp4

### Prerequisites and honest limits

- A real recording when possible; for a synthetic presenter, a locally generated person (preferred) and an on-screen 'synthetic presenter' disclosure; never an identifiable real person without consent.

### Research that grounds the kit

- templates/video/channels/big-think.json
- templates/video/adapters/ai-avatar.json

### Production loop

1. Resolve audience, destination, promise and success metric for the one film.
2. Pick or confirm the format and style inside the kit; write the brief and beat map before generating assets.
3. Verify factual claims and rights before capture/render (see the capability routes the kit names).
4. Produce, review at delivery size (muted / phone / sound), and repair verified defects.
5. Register the exact master with provenance, package the title/thumbnail, and record outcomes.

### Evidence

- An explicit synthetic-presenter disclosure on screen and in the record
- An operator rating >= 9.5 publishable for the first master

### Failure modes

- Rendering a real, identifiable person without permission
- Presenting a synthetic presenter as real
- A talking head with no evidence

### Sources

- templates/video/formats/video-essay.json
- templates/video/adapters/ai-avatar.json

Thin generated skill: edit the kit record in `templates/video/kits/` or add a new one, then run `python3 tools/media-production/video_registry.py validate` and `sync-skills`. Do not edit generated SKILL.md by hand.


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

<!-- generated from templates/video/kits/talking-head-essay.json -->
