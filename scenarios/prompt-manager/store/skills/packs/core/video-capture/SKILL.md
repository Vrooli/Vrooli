---
name: "video-capture"
description: "Capture real product behavior and presentation-owned evidence at a readable scale, with deterministic demo data, clean framing and retained provenance, without confusing fixtures, personal sessions and live workspaces."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "capture", "video-production", "video-research"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "device-studio"]
    commands: ["device-studio renders help", "prompt-manager skill read device-studio"]
  origin:
    kind: "authored"
---
## Video capability: Product Capture and Recording

Capture real product behavior and presentation-owned evidence at a readable scale, with deterministic demo data, clean framing and retained provenance, without confusing fixtures, personal sessions and live workspaces.

**Concern:** capture the recordings and real product proof — The edit receives authentic pixels that show the promised action and result, with enough handles and clean framing to build a legible sequence.

Record: `templates/video/capabilities/capture.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set capture=<route>` overrides a route with a recorded choice.

**Use when:** Whenever the film proves a product workflow, UI state change, responsive experience or device/scene presentation. Before writing the final shot plan: qualify one representative frame and short action sequence on the real build. When a screenshot is static, tiny, shows accidental chrome, or hides the relationship between action and result.

### Inputs and outputs

- **Inputs:** approved promise/proof actions, presentation instance or safe fixture world, safe demo data, shot list/viewport/device plan, capture authorization/safety check
- **Outputs:** raw clean source recordings/stills, trimmed representative proofs with handles, capture provenance/source map, fixture/demo-data disclosure, qualified presentation frames

### Choose a route

- **`browser-recording` — Isolated browser recording** (`owner`: video-studio)
  - Use when: Record multi-step actions on a local fixture with a fresh Playwright browser context.
  - Strengths: Reproducible scripted actions and viewport dimensions; Native video recording from the isolated context
  - Limits: Close the context before reading the recording. Verify that the browser supports video and that FFmpeg is available.; Check the exported picture for cursor position, layout changes and idle frames.
  - Read/source: `templates/video/craft/reference/ui-motion.json`

- **`device-studio` — Device Studio device/scene render** (`owner`: device-studio)
  - adapter `device-studio`; skill `device-studio`; scenarios `device-studio`
  - Use when: For a photographic device scene, physical 3D motion or qualified device-framed shot from existing project media.
  - Strengths: Fixed photographic phone/laptop scenes and qualified physical motion profiles; Immutable shots and render receipts; existing launch-video-shot program contract; 1080p SDR landscape/portrait still/video profiles with verified decode/timing evidence
  - Limits: Consumes existing project and media; importing/inspecting and choosing a usable setup are explicit prerequisites; Some physical motions require a pinned MP4 H.264 SDR output profile; check capability and qualification; Do not treat a generic or conceptual device model as a real product hardware claim
  - Commands/examples: `device-studio projects list` | `device-studio media inspect --help` | `device-studio shots create --help` | `device-studio renders submit --help` | `device-studio renders export --help`
  - Read/source: `scenarios/device-studio/.vrooli/program-runtime/launch-video-shot.json`, `scenarios/device-studio/docs/concepts/INTEGRATIONS.md`, `templates/video/craft/reference/ui-motion.json`

- **`device-control` — Physical device control capture** (`owner`: device-control)
  - scenarios `device-control`
  - Use when: When the authentic proof runs on a real phone or TV and the physical device surface is part of the story.
  - Strengths: Captures real physical device output; Can complement app-only capture when the device experience is the claim
  - Limits: Requires an available controlled environment, consent and safe state; Do not expose notifications, accounts or personal data; capture setup limits belong in provenance
  - Read/source: `scenarios/device-control`, `templates/video/craft/reference/ui-motion.json`

- **`presentation-instance-fixture` — Presentation-instance / fixture capture** (`owner`: target product presentation instance)
  - Use when: When safe fictional demo data is needed and the current build can be driven through a dedicated presentation instance.
  - Strengths: Avoids personal/operator data in public video; Repeatable safe demo world with credible names, histories and results
  - Limits: A UI fixture proves controls/rendering/UI behavior only, not execution, persistence or backend capability; Never paint replacement product text or force internal UI state to fake a successful provider call; Record fixture scope and disclose authored demo data in provenance
  - Read/source: `scenarios/<scenario>/.vrooli/service.json`, `docs/concepts/AUTHORIZATION.md`, `templates/video/craft/reference/ui-motion.json`

- **`ux-capture` — Quick page capture / outline** (`owner`: git-control-tower)
  - Use when: For one page screenshot, frozen HTML or page outline without interaction.
  - Strengths: Fast static page inspection; Useful for scoping and visual reference before recording
  - Limits: A still cannot demonstrate motion or interaction; do not use it as the main proof when an action is the promise
  - Commands/examples: `git-control-tower ux-capture --help`
  - Read/source: `templates/video/craft/reference/ui-motion.json`

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Direct a start/action/payoff sequence, then edit:** Give each selected benefit a readable start, several useful actions and a payoff. Continue past opening/navigation when the next action reveals the capability. Warm fonts/lazy renderers, return to a known start state, let meaningful content settle, capture generous handles before/after actions, and retain raw/rejected takes with reasons. Use shaped scroll velocity: accelerate, coast, ease into a useful detail; pause only where the viewer gains something.
- **Choose viewport, framing and presentation treatment:** Use the actual responsive frontend for mobile; shrinking a desktop capture is not a mobile demonstration. Prefer a clean browser/app frame or deliberate product detail over a half-finished floating rectangle. Establish where a detail came from, motivate the move, retain aspect and return to context. Keep a consistent base viewport/raster across takes; inspect shells for clean proportions and control/caption occlusion. Check native action readability at destination scale; capture enough source material to reframe in the edit.
- **Keep one presentation owner per layer:** Choose the presentation treatment from the shot's purpose: restrained browser/app window on the stage, Device Studio fixed/physical device shot, deliberate direct detail, or compositor-owned chrome around authentic capture. Avoid accidental double browser bars or framing a slide as a monitor. Keep authored titles neutral; do not invent a working address, OS integration or installed-app state. Use scoped export settings; never change global replay configuration for one film.
- **Design the handoff before the device/capture boundary:** Continue the same recording across a device/screen entry when feasible; check last/first decoded frames, screen corners, content, pointer, source clock/rate/aspect and matte. Let the owner's fade settle before surrounding chrome arrives. For camera moves, distinguish the device panel's outer bounds from the contained recording's active bounds and target the latter when matching aspect. Inspect the original media before mapping; a composited device shot is not raw app capture.
- **Stage a credible, safe demo world:** Build a coherent fictional team/project through verified presentation-owned interfaces: credible histories, decisions, names, varied messages and useful previews. Inspect item previews as well as titles; distinct titles over repeated generic histories still look staged. Exercise workflows that matter to the promise; features are options, not a compulsory checklist. Record initial state, actual action, observed result and claim scope.
- **Verify the capture environment and authority:** Distinguish the real presentation instance, a safe fixture presentation instance and the operator's personal/working browser session. Never seed or mutate live workspaces or use personal session data in public video. For fixture voice/chat flows, use the unmodified frontend with contract-conformant capability/signaling and block unhandled traffic; do not paint captions, force internal UI state or fabricate successful live provider execution. Record protected mutations as empty or stop.
- **Retain exact provenance and handles:** Record source path/hash, app build/revision, viewport/device profile, demo-data/fixture scope, capture spec/steps, raw vs trimmed selection, rejected takes with reasons, and presentation owner treatment. Trim after checking first/last decoded frames; representative middle frames miss loading flashes. Keep enough clean source to change framing without recapture.

### Quality signals

- The promised action and resulting state change are visible on screen; a still or opened-and-stopped view is not enough proof.
- Representative full-size frame is legible at the intended player/phone size and no accidental chrome covers controls/tooltips/captions.
- Capture provenance records build, viewport/device, source hash, demo/fixture scope and raw/rejected takes.
- No personal/operator data, protected mutations or painted replacement UI text appear in the capture.
- First/last frames and cut joins have been inspected in the encoded source.

### Failure modes

- Static screenshot of an actionable workflow, or tiny full-window tour of the whole app.
- Stretching/shrinking a desktop capture to stand in for mobile.
- Fake browser/device chrome, invented address, double browser bars or framing the entire slide as a monitor.
- Staged generic histories over credible-looking item titles.
- Forcing internal UI state or painting text to fabricate capability/provider success.
- Using a personal session or modifying live workspace data for a public film.
- Skipping handles/loading states, then discovering flashes or missing frames in the edit.
- Private rendering/Blender worker replacing an unavailable Device Studio owner profile.

### Extend this capability

Add or edit a route/capability JSON record under templates/video/capabilities/, keep the source and limits honest, then run `python3 tools/media-production/video_registry.py validate` and `python3 tools/media-production/video_registry.py sync-skills`. A new tool also needs an adapter record under templates/video/adapters/ when it is a reusable technology.

- Data paths: `templates/video/capabilities/capture.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-research`, `video-edit`, `video-broll`, `video-review`, `device-studio`, `device-control`

### Sources

- docs/research/video/external-skills-2026-12-16.md
- scenarios/device-studio/docs/concepts/INTEGRATIONS.md
- scenarios/device-studio/.vrooli/program-runtime/launch-video-shot.json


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

<!-- generated from templates/video/capabilities/capture.json -->
