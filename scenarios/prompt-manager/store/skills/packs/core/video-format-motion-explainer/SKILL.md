---
name: "video-format-motion-explainer"
description: "Build an animated explainer with one persistent visual object, an animatic-first process, prediction beat, truthful diagram motion and calm legible typography."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "explainer"]
  icon: "shapes"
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
## Practice focus: Motion Graphics Explainer (video-format-motion-explainer)

Build an animated explainer with one persistent visual object, an animatic-first process, prediction beat, truthful diagram motion and calm legible typography. Read the source record at `templates/video/formats/motion-explainer.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer can explain the mechanism back after one watch.

### Format contract

| Field | Value |
|---|---|
| Category | `explainer` |
| Promise | The viewer can explain the mechanism back after one watch. |
| Runtime | 30-180 (default 75) s |
| Aspect | 16:9, 9:16 |
| Channels | youtube, landing-page, x, help-center |
| Evidence grade | `E1` |

### Hook and structure

Open in `3` s using **question-or-paradox**: Start on the puzzling visual or a concrete question; never on a title slate or 'in this video'.

- **question** (0-8 s): One concrete example or paradox on screen.
- **mechanics** (8-40 s): Animate the same object as the rule changes; one idea per scene; prediction beat before reveal.
- **proof** (40-62 s): Show the result/computed check; label boundary conditions.
- **payoff** (62-75 s): Name the abstraction and revisit the opening question.

### Craft decisions

- **Picture:** One visual object persists across scenes; dark calm canvas or one material ground; vector/diagram shapes with strong silhouettes; optional guide character with limited screen time; colour encodes one variable at a time.
- **Type:** One family for labels/equations; animate notation by highlighting the changed symbol rather than redrawing the whole board; captions calm word-rise or broadcast style.
- **Motion:** Stagger and overshoot on key pop; ease both ends; same object morphs between states; no scene-ahead-of-voice; animatic before final render.
- **Sound:** Narration-led 2.2-2.5 words/s; sparse generative/score bed cut to scene changes; one signature sound for the key transformation; silence before prediction.

Design aesthetics to pair or vary: `japanese-swiss`, `surfaces-materials-finishes-fluted-reeded-glass`, `space-age`, `surfaces-materials-finishes-paper`, `botanical`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- Every mathematical or factual anchor is checked at its exact frame.
- A prediction beat and a boundary condition are present for teaching films.

### Production loop

1. Write one question, mechanism, example and boundary; source-check every number.
2. Storyboard beats with the exact object and what changes; build an animatic before polish.
3. Pick one visual style/aesthetic and one typography family; animate state transitions and chapter markers.
4. Check the maths at anchors, caption timing, audio/silence design and comprehension.

### Disclosure and rights

Disclose synthetic voice/imagery; teach only verified claims and cite sources in the description/sidecar.

### Failure modes

- Slides narrating
- Decorative animation that does not show the mechanism
- Too many simultaneous variables
- Unchecked numbers in motion graphics

### Where the evidence lives

- library/video-production-craft/lists/16-explainer-motion-design.md
- library/design-intelligence/lists/19-video-craft.md

Technology routes to consider: `motion-desk`, `hyperframes`, `remotion`, `blender`, `ffmpeg`, `prose-studio`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/motion-explainer.json -->
