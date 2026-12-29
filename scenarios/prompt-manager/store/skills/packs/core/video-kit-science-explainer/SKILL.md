---
name: "video-kit-science-explainer"
description: "Production kit: Science Animation Kit. Produce a drawn science explainer that makes a big idea humane and cites every number."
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
    commands: ["python3 tools/media-production/video_registry.py kits show science-explainer", "python3 tools/media-production/video_capabilities.py plan", "video-studio productions create"]
  origin:
    kind: "authored"
---
## Production kit: Science Animation Kit (`science-explainer`)

Produce a drawn science explainer that makes a big idea humane and cites every number.

A **production kit** is the working environment for a class of film: the technology adapters, formats, code-drawn styles, capabilities and tools that a producer needs, plus the research that grounds the class. Choose a kit at commission time, then make the normal capability/format/style decisions inside it. A kit is a launchpad, not a ceiling: substitute any qualified route and add a record when a recurring need is missing.

- Record: `templates/video/kits/science-explainer.json`
- Kind: `educational`
- Audience / destination: A broad curious audience who want a cinematic, trustworthy take on science.
- Objective: A 5-12 minute drawn science film with one continuous visual metaphor and cited sources.
- Typical runtime: 300-900 s

**Use when:** Produce a drawn science explainer that makes a big idea humane and cites every number.

### Environment (what the kit puts in front of the producer)

- **Technology adapters:** `html-film`, `ffmpeg`, `image-tools`, `blender`
- **Formats:** `video-format-science-animation-explainer`
- **Code-drawn styles:** `flat-vector-explainer`
- **Capabilities:** `research`, `prose`, `voice`, `music`, `edit`, `broll`, `styles`, `review`, `delivery`, `sourcing`
- **Tools / entrypoints:** - python3 tools/media-production/html_film.py render --audit
- python3 tools/media-production/storyboard.py compile
- video-studio register-location

### Prerequisites and honest limits

- The html-film compositor (local Chrome) and FFmpeg; a local TTS voice; optional local image generation for backgrounds.

### Research that grounds the kit

- templates/video/channels/kurzgesagt.json
- templates/video/channels/scishow.json
- docs/research/video/corpora/video-production-craft/lists/16-explainer-motion-design.md

### Production loop

1. Resolve audience, destination, promise and success metric for the one film.
2. Pick or confirm the format and style inside the kit; write the brief and beat map before generating assets.
3. Verify factual claims and rights before capture/render (see the capability routes the kit names).
4. Produce, review at delivery size (muted / phone / sound), and repair verified defects.
5. Register the exact master with provenance, package the title/thumbnail, and record outcomes.

### Evidence

- A clean DOM audit and all film/text/audio floors on the first proof
- Cited sources for every on-screen number
- An operator rating >= 9.5 publishable for the first master

### Failure modes

- Leading with the big claim before the mechanism
- Uncited numbers
- 3D shading that breaks the flat-vector world

### Sources

- templates/video/formats/science-animation-explainer.json
- templates/video/styles/catalog.json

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

<!-- generated from templates/video/kits/science-explainer.json -->
