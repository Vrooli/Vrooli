---
name: "video-format-culture-montage"
description: "The viewer feels the cultural moment and sees the brand as part of it."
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
## Practice focus: Culture Montage (video-format-culture-montage)

The viewer feels the cultural moment and sees the brand as part of it. Read the source record at `templates/video/formats/culture-montage.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer feels the cultural moment and sees the brand as part of it.

### Format contract

| Field | Value |
|---|---|
| Category | `story` |
| Promise | The viewer feels the cultural moment and sees the brand as part of it. |
| Runtime | 60-210 (default 120) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | youtube, landing-page, x |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **cultural-question-open**: Open on a strong real cultural image or movement; hold before any product or logo.

- **world** (0-20 s): A fast, specific cultural opening that names the moment or question.
- **run** (20-90 s): A curated run of real footage and moments that develop the question.
- **product** (90-108 s): The product or platform appears as a small form of the question, not a feature demo.
- **close** (108-120 s): Name and one-line thought; no feature list.

### Craft decisions

- **Picture:** Real archival/found/licensed footage in its own colour and texture; changes format with the story; no unifying fake grade; product appears sparingly and honestly.
- **Type:** One quiet family for query/thought capsules at 4-5% frame height; no big marketing cards over the footage.
- **Motion:** Cut to the track and the story; 6-14 shots per 10 s in the fastest section; let archival format changes read; no decorative glitch spam.
- **Sound:** Licensed music carries the film; real sound bites/media audio where relevant; no generic voiceover tour.

Design aesthetics to pair or vary: `magazine-cover`, `surfaces-materials-finishes-blurred-photo`, `halftone-poem`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- All footage is licensed, public-domain or owned; record licence and attribution.
- Do not use borrowed creator footage or real people's likeness without rights.
- The product stays a question or small presence, not a feature demo.
- Music and archival audio are cleared; no fabricated quotes.
- Disclose AI-generated inserts where used and never pass them as archive.
- End with name and one thought, not a feature list.

### Production loop

1. Define the cultural question and find/clear the footage that carries it.
2. Map the run to a licensed track and decide where the product belongs.
3. Edit from real formats and colours; avoid a fake unifying grade.
4. Mix licensed audio and caption any archival speech accurately.
5. Export with rights, attribution and disclosure.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Unlicensed archival footage
- Fake historical footage passed as real
- Product feature tour in the middle
- One generic grade flattening all sources

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#culture-montage

Technology routes to consider: `ffmpeg`, `audio-tools`, `image-tools`, `remotion`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/culture-montage.json -->
