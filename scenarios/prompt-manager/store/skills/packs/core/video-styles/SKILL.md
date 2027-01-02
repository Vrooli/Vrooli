---
name: "video-styles"
description: "Choose or extend a code-drawn visual style from the film-style library (paper-cut lightbox, blueprint teardown, risograph, swiss motion, CRT ASCII, pixel RPG, flow field and more) so every frame is authored in code with a distinctive, repeatable visual grammar."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "styles", "video-production", "video-edit"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py styles list", "python3 tools/media-production/video_registry.py styles show <id>", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Video capability: Code-Drawn Film Styles

Choose or extend a code-drawn visual style from the film-style library (paper-cut lightbox, blueprint teardown, risograph, swiss motion, CRT ASCII, pixel RPG, flow field and more) so every frame is authored in code with a distinctive, repeatable visual grammar.

**Concern:** choose and apply a code-drawn film-style grammar — A film that looks made by a specific designer in a specific medium rather than default AI motion graphics, with the style invariants kept fixed and the story directed for the brief.

Record: `templates/video/capabilities/styles.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set styles=<route>` overrides a route with a recorded choice.

**Use when:** When a brief can be carried by code-authored motion, type, illustration or diagram instead of captured footage or a video model. When a film must stand out visually by genre: paper lightbox, blueprint, risograph, Swiss motion, CRT ASCII, pixel RPG, flow-field, dataviz, and more. When adding new visual diversity to the showcase or testing a new renderer/style route.

### Inputs and outputs

- **Inputs:** brief, topic, audience, runtime and aspect, chosen style record from templates/video/styles/catalog.json, reference benchmarks used for grammar only, not assets, palette, type and native-move constraints
- **Outputs:** treatment with three candidate structures and one choice, style frames / storyboard rendered with the real code, deterministic HTML/Canvas/SVG composition source and render receipt, film with audio stems, captions/titles and exact-version review record

### Choose a route

- **`code-drawn-style-library` — Code-drawn film style library** (`owner`: tools/media-production + templates/video/styles)
  - adapter `html-film`; scenarios `video-studio`, `prompt-manager`
  - Use when: For stylized motion, illustration, diagram, type or data films written in HTML/CSS/Canvas/SVG/WebGL; choose a style record and direct the story yourself.
  - Strengths: Every frame is authored in code with deterministic window.__renderAt(t) timing and no video-model credit cost; Large taxonomy of visual grammars with fixed invariants that make output recognizably designed; Runs on the local HTML Film adapter with Chrome + FFmpeg receipts and uses the existing film/stem/floor contract
  - Limits: Complex character acting, photoreal people and dense 3D worlds need dedicated 3D/game/capture routes rather than pure 2D code; Styles marked needs_image_generation require an image generator for key illustrations; do not fake them with sloppy code drawings; Layout audit checks DOM text geometry; visuals baked into canvas must be judged from real delivered frames
  - Commands/examples: `python3 tools/media-production/video_registry.py styles list --category paper-print` | `python3 tools/media-production/video_registry.py styles pick --seed 7` | `python3 tools/media-production/video_registry.py pick --format code-drawn-film --style paper-lightbox --seed 7` | `python3 tools/media-production/html_film.py render <composition> --out <dir> --duration <s> --width <w> --height <h> --audit --json`
  - Read/source: `templates/video/styles/catalog.json`, `templates/video/code-film/README.md`, `tools/media-production/html_film.py`, `docs/research/video/code-drawn-film-styles-2026-12-16.md`

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Treatment first, demo code second:** Write three candidate structures and pick one before opening any style demo code. Use demo code only to learn technique (a brush, rig, shader, parallax model), never its story, shots, characters or timeline.
- **Keep the style invariants fixed:** The style's palette, type, texture, motion grammar, camera behaviour and sound palette are fixed. Everything else — story, setting, beats, props, composition — is yours to direct for this topic.
- **Put one medium-native move at the peak:** Design at least one moment only this medium can do (a paper layer folding into a transition, ink blooming into the next scene, a blueprint exploding apart) at the emotional or explanatory peak.
- **Sound matches the material:** Paper sounds like paper, terminals click and hum, metal rings. Use ambience, foley and music as three layers, include real silences and land accents on state changes rather than constant wallpaper.
- **Audit and inspect delivered frames:** Render deterministic frames, run the DOM layout audit, view a contact sheet and at least one full-speed pass, and fix the worst visible defect before scaling the proof.

### Quality signals

- The film is recognizably in its style from a single paused frame without reading the title.
- Every shot fills the frame with a deliberate subject; no tiny centered mockup or default fade slideshow.
- Type is readable at phone width and never collides with or covers the subject.
- Sound design and motion land on the same beats; the style's native move appears once at the peak.
- Style invariants are preserved while the story is fresh and specific to the brief.

### Failure modes

- Copying a reference demo's story, shots or characters instead of learning technique
- Substituting a recolor for a distinct style grammar
- Shipping procedural placeholder art for a style that requires image generation
- CSS transitions, timers or Math.random() leaking non-deterministic state into frames
- Text baked into canvas that is too small, collides, or falls outside safe zones
- Telling the same linear list story in every style

### Extend this capability

Add or edit a style record in templates/video/styles/catalog.json (or scaffold with `new-style`), keep its invariants, code technique, limits and sources honest, then run validate and sync-skills. A new renderer motif can start as an example composition under templates/video/code-film/examples.

- Data paths: `templates/video/styles/catalog.json`, `templates/video/style-skill-template.md`, `templates/video/code-film/README.md`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-edit`, `video-approaches`, `video-craft`

### Sources

- docs/research/video/code-drawn-film-styles-2026-12-16.md
- https://github.com/lemomo-ai/lemo-opuscar
- https://www.tiktok.com/@jncdfqrdhca/video/7717668838673796382
- templates/video/formats/repo-listicle-motion.json


### Guidance postures (skills are launchpads, not ceilings)

The production should record one posture (`strict`, `adaptive`, default, or `open`) and its guidance block. Hard invariants apply in every posture:
- Every input (footage, music, voice, imagery, fonts) has recorded rights and provenance; never use unlicensed third-party material.
- Every delivered version is an exact immutable file with hash and receipts; operator ratings bind to that version only.
- Technical floors (format, loudness, safe zones, typography, captions, export) remain blocking in every posture.
- Claims must be supported by the brief or supplied evidence; AI-generated material is disclosed as the destination requires.
- No demo, sample, draft, mock, status or placeholder labels appear in audience-facing frames; provenance stays in the manifest.
- Operator review authority and publish decisions are never replaced by agent or self scores.

- **strict** — Strict recipe: Follow the selected skills, format, approach and tool recipes closely, working around friction without changing the route.
- **adaptive** — Adaptive: Use the skills, style card and defaults as the starting route, then adapt or replace a step when evidence shows something materially better.
- **open** — Open / surpass: Treat skills, formats and style cards as reference material and a launchpad; compose the strongest result you can and record the departures and craft decisions.

What this skill owns:
- The destination, audience promise, hard invariants, failure modes and evidence pointers.
- A strong starting route with honest limits and extension instructions, not a closed checklist.
What the agent/production owns:
- The concrete directing choices for this brief: structure, visual grammar, references, cuts, sound and rhythm.
- Replacing or extending a route when evidence shows a materially better path, and recording every departure and stronger alternative.

Record every departure from selected guidance in `guidance.deviations` (`note`, `why`, `owner`) with the stronger alternative and why. `video_capabilities.py plan` and `video-studio quality prompt` resolve the same posture directive.

<!-- generated from templates/video/capabilities/styles.json -->
