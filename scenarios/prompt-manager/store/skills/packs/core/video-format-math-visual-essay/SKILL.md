---
name: "video-format-math-visual-essay"
description: "Produce a long-form mathematical visual essay where the idea is seen before it is named, the maths is typeset and transforms continuously, and proof-based claims are machine-checked."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "longform-education"]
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
## Practice focus: Mathematical Visual Essay (video-format-math-visual-essay)

Produce a long-form mathematical visual essay where the idea is seen before it is named, the maths is typeset and transforms continuously, and proof-based claims are machine-checked. Read the source record at `templates/video/formats/math-visual-essay.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer understands one piece of mathematics by watching it move, and can restate it after a single watch.

### Format contract

| Field | Value |
|---|---|
| Category | `longform-education` |
| Promise | The viewer understands one piece of mathematics by watching it move, and can restate it after a single watch. |
| Runtime | 240-1500 (default 600) s |
| Aspect | 16:9 |
| Channels | youtube |
| Evidence grade | `directional` |

### Hook and structure

Open in `8` s using **teacher**: Open on a concrete picture doing something surprising, name the question in one sentence, and promise the structure behind it.

- **cold-open-question** (0-15 s): Show the object of thought doing something unexpected; name the question, not the topic.
- **build-the-toy** (15-120 s): Build the simplest model and let the viewer watch it move; define only the terms this beat needs.
- **reveal-the-rule** (120-300 s): Name the idea once, then show the same rule on a second, different example so it stops looking like a special case.
- **generalize** (300-540 s): Turn one parameter and let the picture change continuously; state what survives and what breaks.
- **payoff** (540-600 s): Land the result, connect it to the opening question, and leave one honest open thread; no summary slide.

### Craft decisions

- **Picture:** A dark stage with luminous strokes and real typeset maths; every change is a continuous transform of the previous state; the camera frames the object of thought; no page chrome.
- **Type:** Typeset maths in a serif/CMU-like face at generous size; labels are part of the diagram; captions optional and minimal; never a caption bar or section label.
- **Motion:** Grow-on, morph, sweep and drag with slow-in/slow-out; holds let a result land; never cut between unconnected states.
- **Sound:** Calm spoken narration over a quiet bed; soft transforms; silence carries the reveal; no meme SFX.

Design aesthetics to pair or vary: `space-age`, `surfaces-materials-finishes-blueprint-grid`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; the first seconds name the subject, artefact or question.
- Every factual claim traces to a cited source or a captured artefact, or is explicitly marked as a gap or an intuition.
- No page chrome: no section labels, slide numbers, headers, footers, counters or progress bars ever appear in frame.
- One idea per beat; every beat resolves before the next begins.
- Type is legible at phone width and stays inside platform masks; captions are timed to the mix.
- Maths is typeset (LaTeX/Typst), never a baked screenshot, and every glyph position is derived per frame.
- At least one worked example generalises a single parameter continuously.

### Production loop

1. Resolve the one idea, the audience and the destination; write the claim/lemma list before any scene.
2. Prove the picture: sketch the transform beat by beat, then implement the scene in Manim with values tracked to narration.
3. Machine-check any proof-based claim with Lean, or mark it as a labelled intuition in the script and on screen.
4. Record narration, then lock the visuals to the measured word timings; keep music and effects as separate stems.
5. Render with receipts, audit the frames for chrome/legibility, review muted and at phone width, then register the exact master.

### Disclosure and rights

State whether each claim is a proof (and whether it was machine-checked), an intuition, or an approximation; state when a visual is illustrative rather than exact.

### Failure modes

- Baking maths as images so steps cannot transform
- Cutting between static states instead of a continuous transform
- Stating a proof that was never actually proved
- Section labels or slide numbers leaking on screen
- Camera movement or colour with no fixed meaning

### Where the evidence lives

- templates/video/channels/3blue1brown.json
- templates/video/styles/catalog.json
- templates/video/adapters/manim.json
- templates/video/adapters/lean-proof.json
- docs/research/video/corpora/video-production-craft/lists/16-explainer-motion-design.md

Technology routes to consider: `manim`, `lean-proof`, `ffmpeg`, `html-film`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/math-visual-essay.json -->
