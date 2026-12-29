---
name: "video-format-product-3d-render"
description: "Produce a 3D product/device hero film with a withheld tease, clear reveal, macro mechanism moments, coherent material/light and clean sound design."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "product-launch"]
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
## Practice focus: 3D Product Hero / Device Film (video-format-product-3d-render)

Produce a 3D product/device hero film with a withheld tease, clear reveal, macro mechanism moments, coherent material/light and clean sound design. Read the source record at `templates/video/formats/product-3d-render.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The product feels physically desirable and its mechanism is understood.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | The product feels physically desirable and its mechanism is understood. |
| Runtime | 20-75 (default 40) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, product-hunt |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **withheld-hero-object**: Open on a macro sliver or one vivid material detail under rim light, not the whole product or a logo.

- **tease** (0-8 s): Macro/metaphor in the dark under one rim light; withhold the whole object.
- **reveal** (8-18 s): Match-cut or boot moment reveals the product and its defining form.
- **mechanism-tour** (18-34 s): Three macro movements each explain/feel like one capability; page reads on beats.
- **close** (34-40 s): 2-word payoff then 1-word mark/URL.

### Craft decisions

- **Picture:** Product as lit object; consistent palette with one accent material/colour; controlled reflections; macro depth of field; negative space; mechanism shown by cutaway/exploded/assembly motion; no generic floating UI.
- **Type:** Lowercase light grotesk or editorial serif; white on dark ground; 2-3 word cards; wordmark last.
- **Motion:** Continuous camera moves/morphs; ease both ends; anticipation before mechanical action; hold the hero after reveal; no linear turntable for 20 s.
- **Sound:** Score/ambient design; mechanical tactile sound on movement; minimal or no voice; end on a clean hit.

Design aesthetics to pair or vary: `surfaces-materials-finishes-thermal-gradient`, `space-age`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- Every rendered frame matches approved product geometry/marks; no imaginary feature.
- Model and material sources are reproducible and licensed.

### Production loop

1. Define the one hero form/material and the mechanism to reveal.
2. Build or source an accurate model: batch a brief through `tools/asset-3d` (Dust/TripoSR/authored or existing mesh) with a data-driven staging recipe, or model it directly; keep the editable source and canonical GLB; light with one key/rim and a controlled ground.
3. Storyboard macro movements and match cuts; render stills/animatic before full motion.
4. Animate camera/materials, sound design, check marks/geometry and export.

### Disclosure and rights

Disclose rendered/generated product imagery; do not show unavailable features or alter shipped marks.

### Failure modes

- Whole device in first second
- Feature labels over a static turntable
- Unlicensed model/mark
- Generic dark-void glow

### Where the evidence lives

- library/marketing-creative/lists/01-video-style-vocabulary.md#3d-product-render
- library/video-production-craft/lists/13-animation-principles-and-timing.md

Technology routes to consider: `blender`, `asset-3d`, `image-tools`, `hyperframes`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/product-3d-render.json -->
