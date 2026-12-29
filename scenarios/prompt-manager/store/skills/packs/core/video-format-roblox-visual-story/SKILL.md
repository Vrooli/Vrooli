---
name: "video-format-roblox-visual-story"
description: "Direct a wordless Roblox Studio film with original characters, a shared prop and a musical payoff."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "game-world"]
  icon: "gamepad"
  status: "active"
  revision: 1
  createdAt: "2026-12-16"
  updatedAt: "2026-12-16"
  requires:
    scenarios: ["prompt-manager"]
    commands: ["prompt-manager skill read", "python3 tools/media-production/video_registry.py"]
  origin:
    kind: "authored"
---
## Practice focus: Roblox Visual Story (video-format-roblox-visual-story)

Direct a wordless Roblox Studio film with original characters, a shared prop and a musical payoff. Read the source record at `templates/video/formats/roblox-visual-story.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A viewer can explain the choice that changes the relationship with the sound muted.

### Format contract

| Field | Value |
|---|---|
| Category | `game-world` |
| Promise | A viewer can explain the choice that changes the relationship with the sound muted. |
| Runtime | 20-120 (default 78) s |
| Aspect | 1:1, 9:16, 16:9 |
| Channels | youtube-shorts, reels |
| Evidence grade | `E1` |

### Hook and structure

Open in `3` s using **gesture**: Show who has the thing both people need. Let a glance connect the two.

- **want** (0-15 s): Establish a contrast through silhouette and posture.
- **choice** (15-23 s): One person gives up an advantage to help the other.
- **reversal** (23-42 s): Let the prop escape. Keep the direction of travel clear.
- **discovery** (42-59 s): Hold the loss. Let one small movement suggest a different kind of success.
- **answer** (59-78 s): Repeat the gesture together. Bring back the prop in an unexpected role.

### Craft decisions

- **Picture:** Use native Studio Play, original articulated rigs, distinct silhouettes and clear eye lines. Check both edges during a chase.
- **Type:** Let acting tell the story. Supply timed sound descriptions separately.
- **Motion:** Block hands on the prop, feet on the ground and head turns toward the next action. Rehearse each transition at real speed.
- **Sound:** Write a motif for a physical action. Withdraw the music for the reversal. Time Foley against the recorded landing frames.

Design aesthetics to pair or vary: `space-age`, `surfaces-materials-finishes-felt`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- Time every musical accent to the encoded action and inspect playback at phone size.
- Identify each actor in silhouette and follow the shared prop through every cut.
- Check Studio chrome, overlays, cursor and duplicate frames on the encoded master.
- Verify a muted viewer can describe the ending. Keep the result unknown until tested.

### Production loop

1. Storyboard the exchange and stage a mute rehearsal.
2. Record a slate and a short proof in Play. Confirm the crop contains both actors.
3. Capture a continuous take and inspect the exported edges and contact frames.
4. Mix original stems, write sound descriptions and register the clean master.

### Disclosure and rights

Document original geometry, performance source, production tools and audio rights.

### Failure modes

- Unclear prop ownership
- Actor leaves the intended crop
- Rigid sliding feet
- Music explains an unreadable gesture

### Where the evidence lives

- tools/roblox-production/CINEMATIC-TAKE.md
- tools/media-production/README.md

Technology routes to consider: `roblox-production`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/roblox-visual-story.json -->
