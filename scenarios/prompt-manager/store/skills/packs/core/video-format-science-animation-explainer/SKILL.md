---
name: "video-format-science-animation-explainer"
description: "Produce a drawn long-form science explainer that teaches the ordinary mechanism first, builds one continuous visual metaphor, and cites every number."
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
## Practice focus: Animated Science Explainer (video-format-science-animation-explainer)

Produce a drawn long-form science explainer that teaches the ordinary mechanism first, builds one continuous visual metaphor, and cites every number. Read the source record at `templates/video/formats/science-animation-explainer.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer feels a large scientific idea made human, and remembers the number or mechanism a week later.

### Format contract

| Field | Value |
|---|---|
| Category | `longform-education` |
| Promise | The viewer feels a large scientific idea made human, and remembers the number or mechanism a week later. |
| Runtime | 300-900 (default 480) s |
| Aspect | 16:9, 9:16 |
| Channels | youtube, youtube-shorts |
| Evidence grade | `directional` |

### Hook and structure

Open in `8` s using **magician-stun-gun**: Open on a startling scale or consequence of an ordinary thing in a drawn scene, and ask the question the film answers.

- **startling-frame** (0-20 s): One drawn image of the consequence; the why-question in one line.
- **ordinary-mechanism** (20-140 s): Explain the ordinary thing first, with the mechanism drawn as a metaphor, before the big claim.
- **zoom-to-scale** (140-300 s): Change scale or time to make the size of the thing physical; keep one continuous metaphor.
- **the-turn** (300-420 s): The bittersweet or surprising turn; one tonal sting; no new jargon.
- **consequence-and-hope** (420-480 s): What it means for the viewer, ending on honest hope or a question, never a summary slide.

### Craft decisions

- **Picture:** Layered flat-vector scenes on a deep saturated ground with one accent; depth from parallax, never 3D shading; characters are readable silhouettes; the metaphor is drawn, not bulleted.
- **Type:** Bold rounded sans for the rare on-screen word; the metaphor carries meaning; captions optional and unobtrusive.
- **Motion:** Hand-paced entrances with slight overshoot, character pops, continuous parallax and layered reveals; holds run longer than ad pacing.
- **Sound:** Cinematic felt/pad music under a warm narrator; subtle whooshes on arrivals; one tonal sting on the turn.

Design aesthetics to pair or vary: `space-age`, `mood-print-looks-botanical-general`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; the first seconds name the subject, artefact or question.
- Every factual claim traces to a cited source or a captured artefact, or is explicitly marked as a gap or an intuition.
- No page chrome: no section labels, slide numbers, headers, footers, counters or progress bars ever appear in frame.
- One idea per beat; every beat resolves before the next begins.
- Type is legible at phone width and stays inside platform masks; captions are timed to the mix.

### Production loop

1. Research the fact to primary sources; script the mechanism before the big claim and have the numbers checked.
2. Draw the metaphor: beat-map the scenes, then build layered flat-vector plates with seeded motion.
3. Record narration after the script is stable; keep music and effects as separate stems.
4. Render deterministically, audit for chrome/legibility, and check scale metaphors still read muted at phone width.
5. Register the exact master with cited sources and the illustration provenance; package the title and thumbnail.

### Disclosure and rights

Cite the sources for every number on screen; disclose when a scene is a dramatisation rather than a measurement.

### Failure modes

- Leading with the big claim before the ordinary mechanism is understood
- 3D shading or photoreal texture that breaks the flat-vector world
- Uniform corporate motion instead of hand-paced character acting
- A palette with many competing accent colours
- Uncited numbers presented as settled fact

### Where the evidence lives

- templates/video/channels/kurzgesagt.json
- templates/video/styles/catalog.json
- docs/research/video/corpora/video-production-craft/lists/16-explainer-motion-design.md

Technology routes to consider: `html-film`, `ffmpeg`, `image-tools`, `blender`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/science-animation-explainer.json -->
