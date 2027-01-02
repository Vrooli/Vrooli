---
name: "video-kit-archive-documentary"
description: "Production kit: Archive / Public-Domain Documentary Kit. Produce an archive documentary that shows primary evidence in order and attributes every asset."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "kit", "documentary"]
  icon: "boxes"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py kits show archive-documentary", "python3 tools/media-production/video_capabilities.py plan", "video-studio productions create"]
  origin:
    kind: "authored"
---
## Production kit: Archive / Public-Domain Documentary Kit (`archive-documentary`)

Produce an archive documentary that shows primary evidence in order and attributes every asset.

A **production kit** is the working environment for a class of film: the technology adapters, formats, code-drawn styles, capabilities and tools that a producer needs, plus the research that grounds the class. Choose a kit at commission time, then make the normal capability/format/style decisions inside it. A kit is a launchpad, not a ceiling: substitute any qualified route and add a record when a recurring need is missing.

- Record: `templates/video/kits/archive-documentary.json`
- Kind: `documentary`
- Audience / destination: Viewers who want the real footage and an honest read of what it shows.
- Objective: A 10-25 minute archive documentary with a source-and-licence inventory for every clip and still.
- Typical runtime: 600-1500 s

**Use when:** Produce an archive documentary that shows primary evidence in order and attributes every asset.

### Environment (what the kit puts in front of the producer)

- **Technology adapters:** `clip-harvest`, `ffmpeg`, `html-film`, `audio-tools`, `video-studio`
- **Formats:** `video-format-archive-documentary`, `video-format-video-essay`
- **Code-drawn styles:** `blueprint-teardown`, `dataviz-story`
- **Capabilities:** `research`, `sourcing`, `prose`, `capture`, `voice`, `edit`, `review`, `delivery`
- **Tools / entrypoints:** - yt-dlp --download-sections "*00:01:00-00:01:20" -f 'bv*+ba' -o clip.%(ext)s <url>
- video-studio register-location <version> --uri file://<clip> --rights public-domain

### Prerequisites and honest limits

- A documented rights/licence decision per archive asset; public-domain or licensed sources preferred; the operator confirms rights before release.

### Research that grounds the kit

- templates/video/channels/everyday-astronaut.json
- templates/video/channels/pbs-space-time.json
- templates/video/channels/pbs-eons.json
- templates/video/capabilities/sourcing.json

### Production loop

1. Resolve audience, destination, promise and success metric for the one film.
2. Pick or confirm the format and style inside the kit; write the brief and beat map before generating assets.
3. Verify factual claims and rights before capture/render (see the capability routes the kit names).
4. Produce, review at delivery size (muted / phone / sound), and repair verified defects.
5. Register the exact master with provenance, package the title/thumbnail, and record outcomes.

### Evidence

- A provenance inventory (source, date, licence) for every asset
- An operator rating >= 9.5 publishable for the first master

### Failure modes

- Unattributed or unlicensed footage
- Stock b-roll standing in for missing evidence
- Treating 'public on the web' as cleared

### Sources

- templates/video/formats/archive-documentary.json
- templates/video/capabilities/sourcing.json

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

<!-- generated from templates/video/kits/archive-documentary.json -->
