---
name: "video-format-device-hero"
description: "The viewer remembers the object and understands what one mechanism does."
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
## Practice focus: Device Hero (video-format-device-hero)

The viewer remembers the object and understands what one mechanism does. Read the source record at `templates/video/formats/device-hero.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer remembers the object and understands what one mechanism does.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | The viewer remembers the object and understands what one mechanism does. |
| Runtime | 30-120 (default 50) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **withheld-object-reveal**: Open on one material or mechanism detail, not the whole product; reveal the object on an ownable cut or boot transition.

- **tease** (0-8 s): A close material, edge or single mechanism detail under dramatic but controlled light.
- **reveal** (8-18 s): The product revealed by a match cut, boot, rotation or shadow reveal.
- **mechanism** (18-40 s): Two or three feature visuals, each showing how a mechanism works rather than naming a spec.
- **close** (40-50 s): Two end cards: one promise in 3-6 words, then the name and one destination.

### Craft decisions

- **Picture:** Frameless macro object on a grounded set or seamless field; perspective-tilted panels; one accent material or ribbon; shallow depth of field that feels lit rather than filtered.
- **Type:** Light geometric or neo-grotesque face, sentence case; claims 4-7% frame height, name tracked in caps; no tiny spec sheet.
- **Motion:** Continuous camera moves, rack focus, matching reveals and exploded-stack motion; 3-6 shots per 10 s; no random particles or glow orbits.
- **Sound:** Music-led with a clear reveal accent and physical foley (click, latch, glass, hinge); optional sparse voice; build to the reveal, then breathe.

Design aesthetics to pair or vary: `surfaces-materials-finishes-fluted-reeded-glass`, `space-age`, `screen-internet-liquid-glass-2025-ios-26`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- Every feature visual answers with a mechanism or visible result, not a spec label.
- Do not show the whole product in the first three seconds unless the object is already famous.
- The hero object stays consistent across shots; no morphing hardware or invented ports.
- No fake UI in a hardware film; if UI appears it is real or clearly a stylised product surface.
- Banned defaults: dark void with small floating element, purple mesh gradient, glow orbs, lens flare spam.
- Legible claim at phone width; end card 3-6 words and one destination.

### Production loop

1. Define the one object and the one mechanism each feature proof must show.
2. Build or capture the hero model with consistent materials, scale and lighting references.
3. Previs the tease, reveal and macro tour with a shot list and camera values.
4. Render the shots, score foley and reveal accents, and review frames at phone width.
5. Export exact object/provenance notes and disclosure for model-backed frames.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Whole product in the first 3 seconds
- Feature spec labels floating in a dark void
- Generic glowing orb gradient
- AI-generated hardware that changes shape between shots

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#device-hero

Technology routes to consider: `blender`, `asset-3d`, `threejs`, `hyperframes`, `remotion`, `image-tools`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/device-hero.json -->
