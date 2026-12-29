---
name: "video-broll"
description: "Create or select supporting inserts, generated plates, 3D scenes, explanatory graphics and owned media that earn their place, with honest medium/action description, licensing and provenance, and never as a substitute for real product proof."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "broll", "video-production", "video-capture"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "image-tools", "graphics-studio", "asset-studio"]
    commands: ["prompt-manager skill read image-tools", "prompt-manager skill read asset-3d", "prompt-manager skill read graphics-studio"]
  origin:
    kind: "authored"
---
## Video capability: B-Roll, Stills and Inserts

Create or select supporting inserts, generated plates, 3D scenes, explanatory graphics and owned media that earn their place, with honest medium/action description, licensing and provenance, and never as a substitute for real product proof.

**Concern:** generate and select b-roll and visual inserts — Inserts make a relationship, metaphor, transition or payoff clearer or more vivid without pretending to be product behavior or unsupported capability.

Record: `templates/video/capabilities/broll.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set broll=<route>` overrides a route with a recorded choice.

**Use when:** When a relationship, physical metaphor, opener, breath/bridge or visual payoff needs imagery beyond direct product capture. When considering generated stills, 3D geometry, code-native graphics, stock or retained plates. When an insert's claim scope, motion description, license or continuity with proof is unclear.

### Inputs and outputs

- **Inputs:** shot purpose/editorial role, approved claims (for deliverables), brief/style/approach, available owned/licensed sources, renderer/staging constraints
- **Outputs:** insert asset(s) with provenance/license, source/derivation hashes and recipe/prompts/model params, medium/action description and claim scope, qualified still/motion sample, continuity/usage plan

### Choose a route

- **`image-tools-generation` — Local image generation / transformation** (`owner`: image-tools)
  - adapter `image-tools`; skill `image-tools`; scenarios `image-tools`
  - Use when: For generated material plates, textures, illustrations or photographic candidates that are conceptual rather than product proof.
  - Strengths: Local image models and deterministic operations with retained receipts; Supports generation/editing/upscaling/segmentation/depth/caption/analysis and image-to-object candidates
  - Limits: Model availability/capability/license must be checked; no claim that generated pixels prove behavior; Keep exact prompt/model/seed/params/rights and unknown fields; no private product data
  - Commands/examples: `image-tools ai list --json` | `image-tools ai generate --help` | `prompt-manager skill read image-tools`

- **`asset-3d` — 3D asset generation and cross-technology transfer** (`owner`: asset-3d)
  - adapter `asset-3d`; skill `asset-3d`
  - Use when: When a 3D prop, material object or spatial scene needs actual geometry/motion (orbit, occlusion, deformation).
  - Strengths: Local routes for image/text-to-3D and authored geometry; transfer to Blender/Three.js/Minecraft/Roblox/glTF/OBJ/FBX/STL; Confined runners, receipts, license policy and preview inspection
  - Limits: Geometry quality/capability requires representative full-size and motion qualification; Don't imply hardware capability with a generic stock asset; generated/illustrative origins must be recorded
  - Commands/examples: `prompt-manager skill read asset-3d` | `python3 tools/asset-3d/asset3d.py --help`

- **`blender` — Blender procedural 3D render** (`owner`: blender)
  - adapter `blender`
  - Use when: For a physical or procedural 3D shot requiring genuine camera motion, lighting, materials, occlusion or articulated action.
  - Strengths: Real 3D pipeline for models, staging, lights, cameras and frames; Data-driven staging already exists for asset previews and staged scenes
  - Limits: Retain `.blend`/scene code, version, engine/device/samples/frames/settings; CPU valid when GPU absent; Qualify one representative still and short motion before scaling; bound render time/memory/cleanup
  - Read/source: `templates/video/craft/3d/staging.json`, `templates/video/adapters/blender.json`, `tools/asset-3d`

- **`threejs` — Three.js / code-native 3D and graphics** (`owner`: threejs)
  - adapter `threejs`
  - Use when: For interactive-feeling product mechanisms, geometry, light and motion easily authored in code or transferred from asset-3d.
  - Strengths: Deterministic browser-friendly 3D and vector/type graphics; Reuses browser/HTML-film or compositor routes
  - Limits: Needs a qualified render/composition path and receipt; keep source and motion deterministic; Don't replace real product UI proof with a hand-rebuilt interface
  - Read/source: `templates/video/adapters/threejs.json`

- **`graphics-studio` — Graphics Studio composition and poster/vector assets** (`owner`: graphics-studio)
  - skill `graphics-studio`; scenarios `graphics-studio`
  - Use when: For designed graphic plates, vector generators, typographic compositions and poster/thumbnail artifacts.
  - Strengths: Catalog, scaffolds, generators, compose/render/legibility/release; Poster archetypes and frozen poster library live in this owner
  - Limits: Poster packaging is distinct from film compositing; A graphic plate is conceptual unless tied to actual data/claim evidence
  - Commands/examples: `graphics-studio catalog --help` | `graphics-studio compose --help` | `graphics-studio legibility --help`
  - Read/source: `scenarios/graphics-studio/skills/graphics-studio/SKILL.md`

- **`owned-licensed-library` — Owned or licensed media library** (`owner`: asset-studio / operator-retained sources)
  - adapter `asset-studio`; skill `asset-studio`; scenarios `asset-studio`
  - Use when: When existing owned footage, photography, music-independent inserts or licensed assets already fit the story.
  - Strengths: Hashes/provenance/rights can be registered and verified; Reuses high-quality prior work instead of generating filler
  - Limits: Rights/license must be explicit; internal candidate does not equal rights-cleared; Do not reuse a prior film's signature motif as a universal template
  - Commands/examples: `prompt-manager skill read asset-studio`

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Choose the medium from what the shot must do:** Verifiable product behavior -> real product capture only. Rich material/silhouette/light with restrained camera move -> generated material still plus camera/light composition (moving a still is generated-still-motion, not modeled deformation/parallax). True orbit/changing occlusion/moving parts/deformation/spatial camera -> procedural 3D geometry. Organic evolving material impractical to model -> locally generated video only after bounded comparison. Simple explanatory relation -> type/geometry code-native composition if clearest.
- **Qualify a single still and short motion first:** Approve a full-size frame for silhouette, material response, edge detail, depth, lighting and text space. Then inspect a short actual motion sequence for parallax, occlusion, temporal artifacts and editorial fit. Compare with the strongest relevant retained reference. If it remains basic, revise the concept or change medium; more noise/glow/samples cannot repair an unhelpful metaphor.
- **Keep proof, opener, bridge and payoff separate:** Proof must be the exact reviewed product capture. Opener/bridge/breath connect story functions briefly; payoff is the actual product result/next action. Generated material stays conceptual and has no claim IDs. Never let abstract b-roll stand in for observed behavior. Match insert composition/motion to the following proof and let proof settle.
- **Describe the action accurately:** Say camera push/light sweep over a raster as generated-still-motion; model orbits/occlusion as procedural 3D; locally generated video as generated-video. Keep conceptual origins/rights in provenance/report. Inspect whether the insert implies unsupported hardware capability, product feature or target; cut misleading shots. No required insert count or duration; no filler.
- **Hash-bound provenance, prompts and licences:** Record exact source/derivation/output hashes, dimensions, origin, rights state, proof scope, editorial role/claim links, capture/generation parameters, exact prompts, model/variant/seed/version/license and unknown fields. Retain original source before derivation; a re-render has a new output hash and needs its own review. Unresolved terms stay private/unresolved; an internal candidate is not rights-cleared.
- **Bound comparisons and avoid model roulette:** Before installing/comparing an unfamiliar generator, read `local-experimentation`; freeze briefs, reference pixels, seeds, duration and trial count. Admit model loading, encoding, inference and decode time; advertised low-VRAM omits headroom/capacity. A refused route is not_tested/investigate; retain baseline. Do not install/stop shared services or start paid routes without authorization.
- **Optional retained B-roll catalog:** If selecting from a B-roll catalog, validate its schema and hash-bound entries, then select by exact product state/role/claim metadata. The receipt proves file identity and catalog completeness, not taste, rights grant or claim truth. Rank/retrieve by matched metadata; review visually and against current product state before use.

### Quality signals

- Insert has a named editorial function (opener/bridge/payoff/meaning) and would be missed if cut.
- Medium matches the action; the viewer is not misled about product behavior, hardware or capability.
- Representative full-size frame and short motion sequence were inspected and approved for craft.
- Provenance includes source/output hash, origin, prompt/recipe/model/seed/license and unknown fields.
- Insert composition/motion hands off to the proof and follows the film's direction/sound/energy.

### Failure modes

- Filler beauty clips or generic glowing orbs unrelated to the product.
- Stock/generated object standing in for real hardware or product behavior.
- Calling a moved raster '3D object animation' or an image-to-video result.
- Unresolved/licensed-looking assets without rights receipts.
- Generating random candidates without matching the film direction/motion/light continuity.
- Spending a large render budget before qualifying one representative frame and motion sample.

### Extend this capability

Add or edit a route/capability JSON record under templates/video/capabilities/, keep the source and limits honest, then run `python3 tools/media-production/video_registry.py validate` and `python3 tools/media-production/video_registry.py sync-skills`. A new tool also needs an adapter record under templates/video/adapters/ when it is a reusable technology.

- Data paths: `templates/video/capabilities/broll.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-capture`, `video-edit`, `video-review`, `asset-3d`, `image-tools`, `graphics-studio`

### Sources

- docs/research/video/external-skills-2026-12-16.md
- tools/media-production/launch/broll_library.py (relocated from launch-video skill)
- tools/media-production/launch/parallax_masks.py (relocated from launch-video skill)
- templates/video/adapters/*.json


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

<!-- generated from templates/video/capabilities/broll.json -->
