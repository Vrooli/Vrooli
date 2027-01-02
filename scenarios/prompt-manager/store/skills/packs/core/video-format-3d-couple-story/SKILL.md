---
name: "video-format-3d-couple-story"
description: "Make a short code-animated 3D couple or relationship story with minimal props, clear blocking, one emotional turn and original audio."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "story"]
  icon: "heart"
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
## Practice focus: 3D Couple Story (Code-Animated) (video-format-3d-couple-story)

Make a short code-animated 3D couple or relationship story with minimal props, clear blocking, one emotional turn and original audio. Read the source record at `templates/video/formats/3d-couple-story.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A tiny relationship moment lands through clear blocking, lighting and a single emotional turn.

### Format contract

| Field | Value |
|---|---|
| Category | `story` |
| Promise | A tiny relationship moment lands through clear blocking, lighting and a single emotional turn. |
| Runtime | 10-35 (default 18) s |
| Aspect | 9:16, 16:9 |
| Channels | tiktok, reels, youtube-shorts, x |
| Evidence grade | `E2` |

### Hook and structure

Open in `2` s using **relatable-micro-moment**: Start inside the ordinary couple moment with a tell that something is about to change; no title.

- **moment** (0-4 s): Two characters in a recognizable shared action; simple set.
- **tell** (4-9 s): One character notices/chooses something; prop or gesture carries it.
- **turn** (9-14 s): Reaction or small reversal; holds on faces/props.
- **afterglow** (14-18 s): One quiet image that resolves the feeling; optional 2-word line.

### Craft decisions

- **Picture:** Simple stylized 3D characters with distinct silhouettes and palette-coded outfits; one warm practical light and one cool fill; minimal room with 2-3 props; camera angles clear on faces/hands; emotion carried by staging and prop.
- **Type:** Very little text: one short line or caption at the turn; use expressive type sparingly; keep safe zones.
- **Motion:** Pose-to-pose with anticipation, overshoot and settle; hold reaction; subtle breathing/head turn; camera motivated by emotion; 2-4 shots or one continuous beat.
- **Sound:** Soft acoustic/ambient loop, one tactile sound on the prop change; optional synthetic voice line; silence before the turn works.

Design aesthetics to pair or vary: `surfaces-materials-finishes-felt`, `botanical`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- Code-built scenes have reproducible source and deterministic seed.
- Emotional beat is readable with sound off through gesture/prop, not caption alone.

### Production loop

1. Write a one-sentence emotional turn and the visible prop/gesture that carries it.
2. Build two distinct character silhouettes and a minimal 2-3 prop set; block key poses first.
3. Animate anticipation/settle, light warm/cool, add sound on the turn; render vertical and landscape.

### Disclosure and rights

Disclose code-generated/synthetic characters; no real-person likeness; own or clear the audio.

### Failure modes

- No recognizable emotional change
- Characters hard to distinguish
- Too many props/explaining text
- Static talking heads

### Where the evidence lives

- https://dsrx.vercel.app/r/couple-story-skill

Technology routes to consider: `remotion`, `three.js`, `blender`, `hyperframes`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/3d-couple-story.json -->
