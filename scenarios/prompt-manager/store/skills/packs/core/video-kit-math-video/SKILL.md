---
name: "video-kit-math-video"
description: "Production kit: Math Video Kit. Produce a mathematics video at 3Blue1Brown-level clarity where the idea is seen before it is named and proof-based claims are checked."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "kit", "educational"]
  icon: "boxes"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py kits show math-video", "python3 tools/media-production/video_capabilities.py plan", "video-studio productions create"]
  origin:
    kind: "authored"
---
## Production kit: Math Video Kit (`math-video`)

Produce a mathematics video at 3Blue1Brown-level clarity where the idea is seen before it is named and proof-based claims are checked.

A **production kit** is the working environment for a class of film: the technology adapters, formats, code-drawn styles, capabilities and tools that a producer needs, plus the research that grounds the class. Choose a kit at commission time, then make the normal capability/format/style decisions inside it. A kit is a launchpad, not a ceiling: substitute any qualified route and add a record when a recurring need is missing.

- Record: `templates/video/kits/math-video.json`
- Kind: `educational`
- Audience / destination: Curious adults and students who want to genuinely understand the maths.
- Objective: A long-form maths essay whose claims are machine-checked where possible and whose visuals transform continuously.
- Typical runtime: 240-1500 s

**Use when:** Produce a mathematics video at 3Blue1Brown-level clarity where the idea is seen before it is named and proof-based claims are checked.

### Environment (what the kit puts in front of the producer)

- **Technology adapters:** `manim`, `lean-proof`, `ffmpeg`, `html-film`
- **Formats:** `video-format-math-visual-essay`, `video-format-guided-lesson`
- **Code-drawn styles:** `manim-math`
- **Capabilities:** `research`, `prose`, `edit`, `styles`, `review`, `delivery`, `sourcing`
- **Tools / entrypoints:** - lean templates/video/math/claims-example.lean
- manim render <scene.py> -qh
- python3 tools/media-production/storyboard.py validate
- video-studio productions create --title "<title>" --format math-visual-essay

### Prerequisites and honest limits

- Manim and a LaTeX toolchain installed; Lean 4 + lake for formal verification; FFmpeg; a narration voice.
- The `lean-proof` adapter is `available` (verified on Lean 4.37.1 with templates/video/math/claims-example.lean); the `manim` adapter is still `planned`, so the first production must prove the render route before scaling.

### Research that grounds the kit

- templates/video/channels/3blue1brown.json
- templates/video/channels/khan-academy.json
- docs/research/video/corpora/video-production-craft/lists/16-explainer-motion-design.md

### Production loop

1. Resolve audience, destination, promise and success metric for the one film.
2. Pick or confirm the format and style inside the kit; write the brief and beat map before generating assets.
3. Verify factual claims and rights before capture/render (see the capability routes the kit names).
4. Produce, review at delivery size (muted / phone / sound), and repair verified defects.
5. Register the exact master with provenance, package the title/thumbnail, and record outcomes.

### Evidence

- One rendered proof film in the manim-math style with a render receipt
- A Lean claims file that compiles and maps stated lemmas to proof terms (done: Lean 4.37.1, ~/.vrooli/evidence/video-lean-proof-2026-12-22/)
- An operator exact-version rating >= 9.5 publishable for the first master

### Failure modes

- Baking maths as images so steps cannot transform
- Stating a proof that was never proved
- Section labels or slide numbers on screen

### Sources

- templates/video/formats/math-visual-essay.json
- templates/video/styles/catalog.json
- templates/video/adapters/manim.json
- templates/video/adapters/lean-proof.json

Thin generated skill: edit the kit record in `templates/video/kits/` or add a new one, then run `python3 tools/media-production/video_registry.py validate` and `sync-skills`. Do not edit generated SKILL.md by hand.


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

<!-- generated from templates/video/kits/math-video.json -->
