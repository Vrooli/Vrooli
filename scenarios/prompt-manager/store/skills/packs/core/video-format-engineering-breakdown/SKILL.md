---
name: "video-format-engineering-breakdown"
description: "Produce a first-principles engineering breakdown with honest trade-offs, correct units and cited performance figures."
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
## Practice focus: Engineering Breakdown (video-format-engineering-breakdown)

Produce a first-principles engineering breakdown with honest trade-offs, correct units and cited performance figures. Read the source record at `templates/video/formats/engineering-breakdown.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer understands why it is built that way, not just that it works.

### Format contract

| Field | Value |
|---|---|
| Category | `longform-education` |
| Promise | The viewer understands why it is built that way, not just that it works. |
| Runtime | 480-1200 (default 720) s |
| Aspect | 16:9 |
| Channels | youtube |
| Evidence grade | `directional` |

### Hook and structure

Open in `8` s using **teacher**: Open on the machine doing its job, then ask the hard problem the design had to solve.

- **the-hard-problem** (0-30 s): The physical constraint the design had to beat, stated simply.
- **first-principles** (30-180 s): Derive what physics allows with a diagram or simple maths.
- **tradeoffs** (180-480 s): Walk the competing options and why one won; show the losing trade-offs honestly.
- **the-solution** (480-660 s): The chosen design, torn down piece by piece with clean diagrams.
- **cost** (660-720 s): What it cost and what it enables; one honest caveat.

### Craft decisions

- **Picture:** Clean technical diagrams, real footage/photos of the system and simple animated derivations; blueprint discipline over decoration.
- **Type:** Technical sans for numbers and units; annotated callouts on diagrams; captions on.
- **Motion:** Diagrams that build in the order the logic requires; exploded views; equations that transform; no gratuitous swoop.
- **Sound:** Measured narration over a restrained score; the machine's own sound as texture; no over-hyped SFX.

Design aesthetics to pair or vary: `hard-tech`, `surfaces-materials-finishes-blueprint-grid`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; the first seconds name the subject, artefact or question.
- Every factual claim traces to a cited source or a captured artefact, or is explicitly marked as a gap or an intuition.
- No page chrome: no section labels, slide numbers, headers, footers, counters or progress bars ever appear in frame.
- One idea per beat; every beat resolves before the next begins.
- Type is legible at phone width and stays inside platform masks; captions are timed to the mix.

### Production loop

1. Research the real numbers and constraints; keep a source map for every figure.
2. Derive the core physics simply before showing the design.
3. Build the diagrams and exploded views; animate only where motion explains the mechanism.
4. Check units, scales and claims against the source map.
5. Register the master with cited figures.

### Disclosure and rights

Cite every figure; distinguish published performance from estimates; disclose any illustrated (rather than photographed) component.

### Failure modes

- Hand-waving the physics
- Diagrams with wrong proportions or units
- Hype language instead of a trade-off
- Uncited performance numbers
- Decoration over mechanism

### Where the evidence lives

- templates/video/channels/real-engineering.json
- docs/research/video/corpora/video-production-craft/lists/16-explainer-motion-design.md

Technology routes to consider: `html-film`, `ffmpeg`, `blender`, `manim`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/engineering-breakdown.json -->
