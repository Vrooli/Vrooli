---
name: "video-format-3d-explainer"
description: "Produce a fast 3D story-explainer reel with a curiosity question, visible causal scenes, a turn/twist and directed voice/sound."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "explainer"]
  icon: "box"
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
## Practice focus: 3D Story Explainer (video-format-3d-explainer)

Produce a fast 3D story-explainer reel with a curiosity question, visible causal scenes, a turn/twist and directed voice/sound. Read the source record at `templates/video/formats/3d-explainer.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A complex fact becomes a sequence of concrete 3D images a viewer can retell.

### Format contract

| Field | Value |
|---|---|
| Category | `explainer` |
| Promise | A complex fact becomes a sequence of concrete 3D images a viewer can retell. |
| Runtime | 35-90 (default 55) s |
| Aspect | 9:16, 16:9 |
| Channels | youtube-shorts, tiktok, reels, youtube |
| Evidence grade | `E2` |

### Hook and structure

Open in `2` s using **what-if-or-forbidden-question**: Open on the first impossible/curious 3D image with a concrete question or claim; no logo.

- **hook** (0-4 s): One arresting 3D image + question in <= 12 words.
- **scenario-one** (4-20 s): Show the first consequence as a moving 3D scene; one camera move.
- **turn** (20-42 s): Escalate or reveal the hidden mechanism/twist; keep causality visible.
- **landing** (42-55 s): Brief explanation and closing image; no recap montage.

### Craft decisions

- **Picture:** Simple 3D models with clear silhouettes, strong single key/rim light, one dominant palette per scene, camera motivated; motion comes from scene mechanics and camera moves, not random shake; text labels only for names/numbers.
- **Type:** Large short captions (3-6 words) or one bold keyword; minimal labels; avoid covering the action; vertical safe-zone checked.
- **Motion:** Fast scene changes on narration beats; ease camera at both ends; animate anticipation and consequence; 4-8 visual changes per 10 s but each readable.
- **Sound:** Synthetic or directed voice at 2.5-3.0 words/s; ambient bed and one impact/stinger on the turn; no wall-to-wall effects; mix -14 LUFS.

Design aesthetics to pair or vary: `space-age`, `surfaces-materials-finishes-thermal-gradient`, `neighbouring-looks-neo-swiss-japanese-swiss`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- Every scene has one visible cause and one effect; no scene exists only to decorate narration.
- 3D claim accuracy and model placement checked at anchor frames.

### Production loop

1. Choose one fact and the exact misconception/curiosity behind it.
2. Write 4-6 scenes with one visual consequence each and a turn; budget words by runtime.
3. Prototype one scene in Blender/code; reuse the staging camera/light recipes in `templates/video/craft/3d/staging.json` and generate props with `tools/asset-3d`, set the light/palette system, then build the rest.
4. Render, check scene causality and caption safe zones, review muted and with sound.

### Disclosure and rights

Disclose synthetic visuals/voice; do not fabricate facts or present speculative outcomes as settled science.

### Failure modes

- Scenes that only illustrate narration
- Logo/title opener
- Generic dark-void glow
- Unclear geography or cause

### Where the evidence lives

- https://dsrx.vercel.app/r/zack-style-explainer-skill
- library/marketing-creative/lists/01-video-style-vocabulary.md

Technology routes to consider: `blender`, `asset-3d`, `hyperframes`, `audio-tools`, `image-tools`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/3d-explainer.json -->
