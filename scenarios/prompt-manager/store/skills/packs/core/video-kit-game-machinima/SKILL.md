---
name: "video-kit-game-machinima"
description: "Production kit: Game Machinima Kit. Produce an original game-world story, experiment or fact short with readable state and a reviewed take."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "kit", "game"]
  icon: "boxes"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py kits show game-machinima", "python3 tools/media-production/video_capabilities.py plan", "video-studio productions create"]
  origin:
    kind: "authored"
---
## Production kit: Game Machinima Kit (`game-machinima`)

Produce an original game-world story, experiment or fact short with readable state and a reviewed take.

A **production kit** is the working environment for a class of film: the technology adapters, formats, code-drawn styles, capabilities and tools that a producer needs, plus the research that grounds the class. Choose a kit at commission time, then make the normal capability/format/style decisions inside it. A kit is a launchpad, not a ceiling: substitute any qualified route and add a record when a recurring need is missing.

- Record: `templates/video/kits/game-machinima.json`
- Kind: `game`
- Audience / destination: Game-audience viewers who expect native capture and readable world state.
- Objective: A 20 s-2 min native game film with an editable world, camera directions and take IDs.
- Typical runtime: 20-120 s

**Use when:** Produce an original game-world story, experiment or fact short with readable state and a reviewed take.

### Environment (what the kit puts in front of the producer)

- **Technology adapters:** `minecraft-production`, `roblox-production`, `ffmpeg`, `video-studio`
- **Formats:** `video-format-minecraft-story`, `video-format-in-this-town-roblox`, `video-format-roblox-visual-story`
- **Code-drawn styles:** `pixel-rpg`, `lowpoly-island`
- **Capabilities:** `research`, `prose`, `capture`, `voice`, `music`, `edit`, `review`, `delivery`
- **Tools / entrypoints:** - python3 tools/minecraft-production/board_rehearsal.py EXPERIMENT.json
- python3 tools/media-production/game_rehearsal.py cadence take.mp4
- python3 tools/media-production/kit_delivery.py --help

### Prerequisites and honest limits

- A licensed game session and matching client; an editable world/place; a recorder; the game skills video-studio-minecraft and video-studio-roblox.

### Research that grounds the kit

- templates/video/channels/mrbeast.json
- templates/video/formats/minecraft-story.json
- templates/video/formats/in-this-town-roblox.json

### Production loop

1. Resolve audience, destination, promise and success metric for the one film.
2. Pick or confirm the format and style inside the kit; write the brief and beat map before generating assets.
3. Verify factual claims and rights before capture/render (see the capability routes the kit names).
4. Produce, review at delivery size (muted / phone / sound), and repair verified defects.
5. Register the exact master with provenance, package the title/thumbnail, and record outcomes.

### Evidence

- A rehearsed take where the first action and last reaction survive the trim
- An operator rating >= 9.5 publishable for the first master

### Failure modes

- Teleport spam instead of locomotion
- Four stills passed off as motion
- An unreadable world state

### Sources

- templates/video/formats/minecraft-story.json
- templates/video/formats/roblox-visual-story.json
- scenarios/video-studio/skills/video-studio-minecraft/SKILL.md
- scenarios/video-studio/skills/video-studio-roblox/SKILL.md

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

<!-- generated from templates/video/kits/game-machinima.json -->
