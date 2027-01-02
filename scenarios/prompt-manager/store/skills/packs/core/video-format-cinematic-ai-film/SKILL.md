---
name: "video-format-cinematic-ai-film"
description: "Write and produce a compact cinematic AI short film with a shot list, locked identity continuity, a visual twist and designed sound."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "story"]
  icon: "film"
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
## Practice focus: Cinematic AI Short Film (video-format-cinematic-ai-film)

Write and produce a compact cinematic AI short film with a shot list, locked identity continuity, a visual twist and designed sound. Read the source record at `templates/video/formats/cinematic-ai-film.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A viewer stays for the turn and re-reads the opening image differently at the end.

### Format contract

| Field | Value |
|---|---|
| Category | `story` |
| Promise | A viewer stays for the turn and re-reads the opening image differently at the end. |
| Runtime | 20-60 (default 30) s |
| Aspect | 16:9, 9:16, 2.39:1 |
| Channels | youtube, x, tiktok, reels |
| Evidence grade | `E2` |

### Hook and structure

Open in `2` s using **unexplained-image**: Frame 0 holds one striking, specific image with a visible clue; no text preamble, no establishing drone shot.

- **image-hook** (0-4 s): One uncanny or specific image; clue planted.
- **setup** (4-12 s): Show the simple rule or action; one character, one goal.
- **escalation** (12-22 s): A visible consequence or reversal; short shots on movement.
- **twist** (22-27 s): The opening clue pays off; hold one beat.
- **land** (27-30 s): One closing image or line; no credits montage.

### Craft decisions

- **Picture:** Locked cast/location/style identity blocks across shots; one motivated key light and consistent grade; shallow depth of field; shots 2-4 s; practical detail over spectacle; keep continuity of props/costume/time of day.
- **Type:** Minimal: subtitle/forced line or one short end title; never cover the twist; captions as sidecar or broadcast style.
- **Motion:** Slow push or locked frame per shot; cut on action; no random camera drift; match action across cuts; generate/select stills or clips against the exact shot list.
- **Sound:** Designed ambience + one music cue rising to the twist; short voice/dialogue only if it adds; sound effects land on visible action; keep true peak under -1.5 dBTP.

Design aesthetics to pair or vary: `surfaces-materials-finishes-thermal-gradient`, `japanese-swiss`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- Continuity locked: same character, costume, prop, location and light across shots.
- The twist is set up by a visible frame-0 clue; no narration explaining the surprise.

### Production loop

1. Design the twist and the frame-0 clue before anything else.
2. Write 5-12 shots with action, framing, continuity block and duration; generate/select keyframes.
3. Generate or capture clips against locked references; reject drift and continuity breaks.
4. Cut, design sound to the twist, check continuity and output disclosure/provenance.

### Disclosure and rights

AI-generated imagery/voice must be disclosed; synthetic faces are not real-person likeness; record model/licence provenance.

### Failure modes

- Twist not planted in opening frame
- Character drift across shots
- Random slow camera drift
- Narration explaining the entire plot

### Where the evidence lives

- https://dsrx.vercel.app/r/cinematic-ai-film-skill
- library/video-story-and-formats/lists/04-story-structure.md

Technology routes to consider: `image-tools`, `ai-gateway`, `hyperframes`, `ffmpeg`, `audio-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/cinematic-ai-film.json -->
