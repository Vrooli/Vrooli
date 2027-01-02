---
name: "video-format-title-sequence"
description: "The viewer knows the series name, its world and its tone before the first scene."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "product-launch"]
  icon: "video"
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
## Practice focus: Title Sequence (video-format-title-sequence)

The viewer knows the series name, its world and its tone before the first scene. Read the source record at `templates/video/formats/title-sequence.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer knows the series name, its world and its tone before the first scene.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | The viewer knows the series name, its world and its tone before the first scene. |
| Runtime | 8-25 (default 15) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `1` s using **type-in-world-reveal**: Start with the motif or type already moving; never hold a static title card for the whole sequence.

- **motif** (0-4 s): One material, motion or geometric motif establishes the world.
- **title** (4-11 s): The title lock-up forms from the motif; one line of promise or episode context appears.
- **close** (11-15 s): Name or episode card settling into the next scene's ground.

### Craft decisions

- **Picture:** One strong motif or material, often in motion; type and image share the same geometry; no stock intro template or generic particles.
- **Type:** One display face with deliberate tracking; title at 8-18% frame height; 1-6 words; optional tracked mono subtitle.
- **Motion:** Form the title from the world's motion (assemble, draw, warp, cut); 1-2 s per state; ease both ends; no uniform fade-in on all layers.
- **Sound:** A short musical sting or rhythmic bed with one designed sound for the title arrival; no voice unless the sequence is a spoken opener.

Design aesthetics to pair or vary: `space-age`, `historic-movements-constructivism-agitprop-c-1915-1935`, `surfaces-materials-finishes-thermal-gradient`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- Title reads clearly at phone width and is never cropped below 60% of any word.
- No generic stock intro template, particle cloud or template whoosh.
- One motif or material carries the whole sequence; do not mix three unrelated looks.
- The sequence is self-contained and under 25 seconds.
- Use real series/product names and episode labels only.
- End with the title settled or handing off to the first scene, not a feature list.

### Production loop

1. Decide the series name, episode context and one motif that belongs to its world.
2. Storyboard 3-4 title states with the arrival motion, not only end frames.
3. Build the title as editable type and geometry with a shared ease language.
4. Score the sting and verify the title stays legible in motion and at phone width.
5. Export the master with title/source notes.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Static title card held for 15 seconds
- Generic particles or stock intro template
- Unreadable cropped title
- Three unrelated aesthetic references in one opener

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#title-sequence

Technology routes to consider: `hyperframes`, `remotion`, `threejs`, `blender`, `ffmpeg`, `audio-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/title-sequence.json -->
