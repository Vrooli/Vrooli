---
name: "video-format-abstract-brand-film"
description: "The viewer associates the brand with one distinctive, memorable world and idea."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "story"]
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
## Practice focus: Abstract Brand Film (video-format-abstract-brand-film)

The viewer associates the brand with one distinctive, memorable world and idea. Read the source record at `templates/video/formats/abstract-brand-film.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer associates the brand with one distinctive, memorable world and idea.

### Format contract

| Field | Value |
|---|---|
| Category | `story` |
| Promise | The viewer associates the brand with one distinctive, memorable world and idea. |
| Runtime | 15-60 (default 30) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **material-motif-claim**: Open on the material/motif already in motion; land a short claim card before any product shot.

- **world** (0-8 s): One material or motif establishes the brand world and a first claim card.
- **variation** (8-20 s): The motif transforms or repeats to build meaning; no product feature tour.
- **product** (20-27 s): The product appears briefly as a real block inside the same world.
- **close** (27-30 s): Name and one line, then nothing.

### Craft decisions

- **Picture:** One material, texture or geometric motif with controlled colour; product is a short real insert, not a full UI tour; no generic abstract gradient mesh.
- **Type:** One display or grotesk family; 1-4 word cards at 6-9% frame height; one accent word; no paragraph copy.
- **Motion:** Motion follows the material (flow, fold, ripple, shatter, extrude); slow enough to read, varied over 30 s; no random particle soup.
- **Sound:** A composed sound world and one musical phrase; foley matched to material; sparse or no voice.

Design aesthetics to pair or vary: `surfaces-materials-finishes-water-ripples`, `surfaces-materials-finishes-thermal-gradient`, `supergraphics`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- One material or motif owns the world; do not mix unrelated textures.
- The product appears as a real, recognizable block, not an invented shape.
- Claim cards are <=4 words and legible at phone width.
- No banned AI-default purple mesh gradient or glowing orbs unless justified as the world's material.
- Sound and image share one rhythm; no generic whoosh on every transition.
- End with name and one line; no feature list.

### Production loop

1. Name the one idea and choose one material or motif that carries it.
2. Build a 3-4 beat visual score before choosing final shaders or renders.
3. Render material tests at phone width and reject the default gradient look.
4. Composite the product block inside the world and score sound as one phrase.
5. Export with provenance and disclosure.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Generic purple gradient mesh
- Random particle soup
- Long product feature tour
- Unrelated materials stitched together

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#abstract-brand-film

Technology routes to consider: `threejs`, `blender`, `remotion`, `hyperframes`, `ffmpeg`, `audio-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/abstract-brand-film.json -->
