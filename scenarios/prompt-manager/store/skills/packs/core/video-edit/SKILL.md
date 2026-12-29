---
name: "video-edit"
description: "Assemble chosen evidence, type, motion, transitions, grade, captions and stems into the film using a compositor/renderer route that fits the approach, assets and brief; keep editable sources and receipts, and add a new route freely when an existing one cannot meet the destination."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "edit", "video-production", "video-prose"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/html_film.py render --help", "python3 tools/media-production/html_film.py audit --help", "python3 tools/media-production/film.py --help", "python3 tools/media-production/text_layers.py compile --help", "node packages/video-floors/bin/rules.mjs evaluate --help", "python3 tools/media-production/video_craft.py plan --format <id> --seed <n> --json"]
  origin:
    kind: "authored"
---
## Video capability: Editing, Compositing and Render Routes

Assemble chosen evidence, type, motion, transitions, grade, captions and stems into the film using a compositor/renderer route that fits the approach, assets and brief; keep editable sources and receipts, and add a new route freely when an existing one cannot meet the destination.

**Concern:** edit, composite and render the picture — A legible, intentional, deterministic picture master whose motion and layout serve the story and can be reviewed, revised and paired with swappable audio.

Record: `templates/video/capabilities/edit.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set edit=<route>` overrides a route with a recorded choice.

**Use when:** After direction/script/previs and asset capture or generation, to build the picture. When choosing or revisiting the renderer/compositor or motion/type/transition approach. Before full renders: storyboard/audit/representative frame checks.

### Inputs and outputs

- **Inputs:** chosen approach/direction + style tokens/assets, script/voice timings + shot proof assets, caption/overlay kit/safe zones, audio stems/recipe, renderer capabilities and receipt requirements
- **Outputs:** editable composition/project source, silent picture master + render receipt/hashes, storyboard/frames + composition audit where applicable, text layer record/evaluation, film folder with stems/deliveries, handoff to review/delivery

### Choose a route

- **`html-film` — HTML Film deterministic Chrome compositor** (`owner`: tools/media-production)
  - adapter `html-film`
  - Use when: For DOM/typography/motion compositions with real captures, vector/Canvas/WebGL inserts and deterministic time-driven frames; a strong local default when the approach is HTML-native.
  - Strengths: Deterministic `window.__renderAt(t)` frame stepping (no wall-clock CSS transitions); Local Chrome + FFmpeg with render receipt pinning composition bytes/Chrome/dimensions/output SHA; Storyboard sampling and DOM layout audit (off-canvas/clipped/overlap/tiny text/page chrome) plus optional marked graphic/text collision checks via `data-audit-collide`; First-class type/3D/browser capability
  - Limits: DOM/DOM text geometry and marked `data-audit-collide` graphics only; unmarked pixels baked into images/canvas are not inspected by the collision audit; Silent picture only; audio/stems assembled through scene_audio/film.py; Composition authors must keep timing deterministic and content readable; audit checks geometry, not taste
  - Commands/examples: `python3 tools/media-production/html_film.py storyboard <composition> --out <dir> --duration <s> --times <t,...> --json` | `python3 tools/media-production/html_film.py audit <composition> --duration <s> --json` | `python3 tools/media-production/html_film.py render <composition> --out <dir> --duration <s> --title <title> --json`
  - Read/source: `tools/media-production/html_film.py`, `templates/video/html-film/README.md`, `templates/video/adapters/html-film.json`, `templates/video/craft/reference/`

- **`hyperframes` — HyperFrames managed composition/render** (`owner`: hyperframes)
  - adapter `hyperframes`
  - Use when: When the film benefits from HyperFrames' composed blocks/motion pipeline or existing managed host route.
  - Strengths: Composed motion blocks/components and managed host rendering; Upstream references/skills can inform motion once frozen into the production
  - Limits: Freeze inputs/provenance through the production tools; no upstream self-update or feedback commands from a film; Read only relevant upstream guidance at the recorded commit in a scratch/session context; capacity/RAM/CPU/disk admission belongs to the managed owner; Use declared adapter/route rather than assuming it is installed; check availability/prefer another route if unfit
  - Read/source: `templates/video/adapters/hyperframes.json`, `docs/research/video/external-skills-2026-12-16.md`

- **`remotion` — Remotion React/code video renderer** (`owner`: remotion)
  - adapter `remotion`
  - Use when: For React/TypeScript component-driven motion that fits the team's code composition workflow better than HTML film or HyperFrames.
  - Strengths: Component model with props, timelines and reusable React motion; Good for data-driven/explainer/product UI compositions if a qualified render setup exists
  - Limits: Requires a supported/installed Remotion project and render capability; don't force the story into it; Keep source project/export/receipts and deterministic frame rendering; check licenses/render limits
  - Read/source: `templates/video/adapters/remotion.json`

- **`blender` — Blender 3D animation/render** (`owner`: blender)
  - adapter `blender`
  - Use when: When the picture is a genuine 3D scene/object animation with camera, lights, materials, occlusion or articulated motion.
  - Strengths: Real procedural 3D rendering with editable scene/camera/light data; Staged lighting/camera/world recipes already exist for asset previews/scenes
  - Limits: Heavier render budget; qualify representative still/motion before scaling; Retain scene/settings/version/device/samples and bound CPU/memory/disk/cleanup; not a general UI motion tool
  - Read/source: `templates/video/craft/3d/staging.json`, `tools/asset-3d`, `templates/video/adapters/blender.json`

- **`threejs` — Three.js / Web 3D composition route** (`owner`: threejs)
  - adapter `threejs`
  - Use when: For code-authored 3D/geometry/light motion rendered in a browser/compositor or captured deterministically.
  - Strengths: Rich deterministic web 3D/2D graphics with local browser rendering; Transfers from asset-3d and can embed in HTML-film-like routes
  - Limits: Needs a qualified deterministic capture/render path and receipt; Clock/random controls must be time-driven; screenshot/capture must avoid wall-clock drift
  - Read/source: `templates/video/adapters/threejs.json`

- **`ffmpeg` — FFmpeg assembly/encode/processing** (`owner`: ffmpeg)
  - adapter `ffmpeg`
  - Use when: For deterministic trim/concat/encode/mux/audio-video operations, simple transformations or finishing an existing picture master.
  - Strengths: Fast local encoding, stream copy, loudness/packet inspection, frame/contact sheet extraction; Canonical for audio mix/mux and swap workflows via film.py/scene_audio.py
  - Limits: Not a rich motion-design compositor; overlays/transitions built only in ffmpeg filters can become hard to maintain/inspect; Keep picture pristine and verify frames/codec/timebase; no wall-clock/dynamic codecs surprises
  - Read/source: `templates/video/adapters/ffmpeg.json`, `tools/media-production/film.py`

- **`custom-route` — Bring/register another trusted aligner/compositor** (`owner`: authoring agent + templates/video)
  - Use when: When an available trusted tool (e.g. another renderer/editor/plugin) fits the destination better than the catalog routes.
  - Strengths: Keeps agents free to choose the best available tool rather than lock into HyperFrames/html-film; Adding a reusable route is one adapter/route JSON record + skill/docs, no engine surgery
  - Limits: Must preserve deterministic source/render receipt, provenance, layout/quality checks, and safe local operation; Don't write a private one-off script inside a skill; document the route and add a capability route/adapter so later films benefit
  - Commands/examples: `prompt-manager skill read video-edit` | `python3 tools/media-production/video_registry.py validate`
  - Read/source: `templates/video/adapters/html-film.json`, `templates/video/capabilities/README.md`

- **`manim` — Manim mathematical renderer** (`owner`: manim adapter)
  - adapter `manim`
  - Use when: When the film is mathematical or a precise diagram animation where formulae and transforms must be exact and continuous.
  - Strengths: Exact typeset math and continuous transforms; Deterministic frames and receipts; Purpose-built for proof and explainer visuals
  - Limits: Not installed in the current environment; prove one scene before relying on it; Heavy for non-mathematical motion; pair with a compositor for live UI or capture
  - Commands/examples: `manim render <scene.py> -qh`
  - Read/source: `templates/video/formats/math-visual-essay.json`, `templates/video/adapters/manim.json`

**Selection:** mode `seeded`; starter routes: `html-film`, `hyperframes`. `video_capabilities.py plan --seed <seed>` chooses among the starter routes deterministically; override any route with `--set edit=<route>`. Non-starter routes remain available when they fit better.

### Working methods (strong defaults, not laws)

- **Choose the route from the film, not habit:** Identify what carries the story (real UI plane, typography/metaphor, 3D object/material mechanism, captured device motion, code graphic) and choose a qualified route with that strength. Compare representative capability before a full render; switch/add a route rather than fighting a tool that cannot express the idea. Renderer choice follows approach/assets/brief.
- **Deterministic, inspectable time:** Drive frame state from explicit time (`window.__renderAt(t)` or equivalent), not CSS wall-clock transitions, timers, random per-frame state or a screen recorder. Render storyboard/keyframes before a full render; keep editable source + render receipt pinning project bytes, tool identity, dimensions, frame count and output SHA. Inspect exported frames, not just browser previews.
- **Motion, cuts and transitions with purpose:** Plan anticipation → action → settle → hold; vary pace around proof; let a still camera be strong when it is. Cuts land on motion/beat where appropriate, every shot resolves, transitions carry shape/color/action rather than default crossfades/fades everywhere. Avoid moving the frame while useful behavior is unseen. No effect exists just because it is available; finish 'this makes the viewer notice…' with a real answer.
- **Type, overlays and claims on screen:** Compile captions/overlays through the craft kit/data (`text_layers.py`) and evaluate the text floor report. Keep one accent meaning, legible hierarchy at phone/muted width, no accidental engine labels/debug copy or deck chrome, no overlap/clipping/off-canvas/tiny text. On-screen words are approved copy, not filler; no invented metrics or reconstructed product UI claims.
- **Assemble picture and audio without losing editability:** Keep a silent picture master separate from `dia`/`mx`/`fx` stems using the film folder contract (`film.py`): `init`, `attach-picture`, `ingest-music`/`swap-*`, `seal`, `lint`, `check`, `otio`. Swap audio with stream copy so picture is untouched; measure loudness and check sync on the delivered file. Render channels/ratios from source where feasible, not destructive crops.
- **Audit rendered composition geometry before declaring complete:** For DOM/HTML routes run `html_film.py audit` at representative times and fix off-canvas, clipping, overlap, tiny text and page-chrome defects before the full render; inspect full-resolution frames/storyboard from the delivered master as well. Other renderers need an equivalent visual/storyboard/frame inspection and the format/craft gates. A clean technical render never replaces full-resolution review and exact-version operator judgment.
- **Freeze inputs and retain receipts:** Keep immutable source separate from derived audio/picture/text; pin tool/composition/asset hashes and render receipts. Freeze declared inputs before a managed render, verify after, and retain failed exports/corrections as evidence without overwriting earlier deliveries. No autoplay/provider network calls inside frame state.
- **Use measured craft priors as a launchpad:** Query templates/video/craft/reference/ (motion durations and eases, shot cards, joins, camera families, UI timing, sound palettes, type/layout rules) and compile a seeded starting plan with video_craft.py plan. Keep what serves the brief, override what does not, and record stronger departures; a prior is never a ceiling.

### Quality signals

- A representative still and short motion sample were qualified on the chosen route before full render.
- Frame state is time-deterministic; render/storyboard/receipt files exist and bind source/tool/output hashes.
- Rendered DOM composition audit passes where applicable; full-resolution exported frames/storyboard were inspected.
- Text/overlay floors pass; captions/timing/copy are legible at phone width and muted.
- Film folder has clean editable source, silent picture, stems and passing `film.py lint/check`; audio swaps preserve picture.
- No unapproved claimed content or accidental debug/chrome text appears in picture.

### Failure modes

- Choosing HyperFrames/html-film by habit rather than by the film's needs.
- Trusting browser preview or storyboard thumbnail instead of decoded export frames.
- CSS/JS wall-clock transitions, timers or random frame state that drift in rendering.
- Static screenshot panning presented as motion design.
- Clipping/overlap/off-canvas/tiny text/page chrome passing into a render.
- Unreadable full-window UI; useful behavior masked by decorative effects.
- One baked final.mp4 losing swappable stems/editable source.
- Hand-rebuilding a product UI in HTML/canvas instead of using real capture.
- Writing private render/capture scripts inside a skill instead of registering the route/adapter.

### Extend this capability

Add or edit a route/capability JSON record under templates/video/capabilities/, keep the source and limits honest, then run `python3 tools/media-production/video_registry.py validate` and `python3 tools/media-production/video_registry.py sync-skills`. A new tool also needs an adapter record under templates/video/adapters/ when it is a reusable technology.

- Data paths: `templates/video/capabilities/edit.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-prose`, `video-capture`, `video-broll`, `video-voice`, `video-music`, `video-review`, `video-delivery`, `video-craft`

### Sources

- templates/video/adapters/*.json
- tools/media-production/html_film.py
- templates/video/html-film/README.md
- tools/media-production/film.py
- tools/media-production/text_layers.py
- packages/video-floors/README.md
- templates/video/craft/
- docs/research/video/external-skills-2026-12-16.md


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

<!-- generated from templates/video/capabilities/edit.json -->
