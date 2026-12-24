# Open qualification work

Record the observable gap, its owner and what would close it. Keep secrets, captured screens, machine identifiers and buyer data in the private receipt. Earlier experiments live in [the research archive](goal/device-control-maturity/archive/) and repository history.

## Entries

### 2026-12-23 — Local host-desktop live graph qualified without approval gate (D-138)

The local operator's host-desktop graph path no longer requires an Agent
Manager run, host-desktop turn request, or share prompt (which contradicted
the prior desktop-access decision). It uses the signed local helper directly
under the exclusive local control claim and fresh-frame revision checks; the
claim is released after observation/action/run. Approved Agent Manager turns
remain supported as a fallback path for runs that already hold one.

Evidence: live CLI with default `DEVICE_CONTROL_DESKTOP_CONSENT=disabled`
created session `0a3c7ab1-a127-454b-b27b-1c3e1f2ed28d` with no prompt; run
`aefeea5b-0d82-4147-aac4-e0bf7ba4af6c` passed graph
`observer.frame → policy.rules ArrowUp → verifier.action` in 4,407 ms
(`goal_verified=true`, 1 action, 2 planner calls, 0 inference); surface
returned `driver=idle` and no live lease remained. `go test
./internal/control` signed-helper Xvfb tests cover local path, approved-turn
fallback, no-helper fail-closed, and foreign-run denial.

### 2026-12-23 — Approved signed desktop turns join live graphs (D-137)

Live agent sessions on `host-desktop` now bind only to a current approved
`DesktopAgentTurn` after the request's verified Agent Manager run passes the
grant verifier. The `desktop-agent` strategy maps single-use fresh helper
frames, screen/display state and tap/navigation key input; the agent loop
reuses the held desktop turn lease instead of acquiring a competing lease.
Without a turn or with a foreign run, session creation/observe/act/run fails
closed with explicit approval guidance.

Evidence: signed helper integration test on a private Xvfb display passed a
live graph in 37 ms (`goal_verified=true`, 1 action, 2 planner calls, 0
inference); `xdotool` confirmed the tap at `320,240`. `go test ./internal/control
./handlers/control -count=1` passes. Live `agent-session create host-desktop`
now returns the explicit approved-turn error; an actual host desktop turn
was not available for approval because the environment's Agent Manager
attach request was refused (no eligible Web Console run) and the local human
share review is a human-only decision. That approval clears the remaining
live qualification.

### 2026-12-23 — Browser accessibility semantics join live graphs (D-136)

Managed browser targets now expose a bounded normalized accessibility tree
through the shared semantic snapshot vocabulary, including opaque per-element
refs, and advertise `semantic-target` without fabricating pixel bounds. The
driver requires an active workspace control scope for accessibility reads and
typed reference actions on managed-target sessions; the target service
installs/reuses a short-lived origin-bound view scope for observation and
clears it before navigation/restoration so the driver's navigation guard does
not block later cross-origin moves. Semantic-target flow uses a unique
actionable reference first and retains the visual resolver fallback.

Live evidence: target `a9e1ede6-c4c3-4a87-8448-39c84402a23f`, session
`fc2c191d-0253-4254-a7d5-2b25333fd3ea`, run
`73d0c875-6361-4876-bec5-e299fd38332b` passed a semantic-only graph in 114 ms
with one action, two planner calls, zero inference and `goal_verified=true`;
frame OCR read `Done` and `ACTIVATED`. After API restart and page reload, run
`7fbe2d22-98c3-4157-a708-8f7d4cdafa30` passed in 118 ms. A first post-reload
run `042561c8-ef65-4120-83e6-468a0e016807` failed because an earlier expired
owner scope caused navigation to `chrome-error://chromewebdata/`; clearing
owner scopes on navigation/restoration fixed the defect and the next run
passed.

Remaining gap: none for local operator execution; local host-desktop live
graphs now use the signed helper directly with default consent disabled (D-138).
The approved Agent Manager desktop-turn path remains for remote/Web Console
agent runs that request a reviewed turn.

### 2026-12-23 — Managed browser target live graph qualification

Live agent sessions and graphs can now address an open managed browser target
with `browser:<target-uuid>` (D-135). `strategy/browsertarget` maps only the
target's proven frame/state/tap/key/text modalities onto the strategy
contract; every actuation claims and releases the target's own control lease,
and the control service refreshes the synthetic browser device record on
create, observe, act and run. Host desktop remains on its separate signed
portal/Agent Manager grant path.

Live evidence: target `a9e1ede6-c4c3-4a87-8448-39c84402a23f` at 800x600,
session `00ed2397-5f4d-42f7-a82c-0d868d6df951`, run
`6c60927f-be25-453c-a74f-1462aeeb5cee` passed in 335 ms with two actions
(focus tap, then OCR text), three ticks, two OCR executions, zero errors or
inference calls and frame OCR reading `HELLO`. After prototype restart the
session restored suspended; resume plus state observation reopened the saved
URL, returned `screen_state=on`/`lock_state=unlocked`, and run
`af9239d4-cdd3-44f0-8f0d-32c7280c3682` passed in 400 ms with input OCR
`HELLO`.

Remaining gaps: host desktop live graph qualification still needs the signed
portal/Agent Manager path. Browser accessibility semantics and reference
activation were completed in D-136 below. Owner: Device Control
runtime/benchmark team.

### 2026-12-23 — Live OCR/typing, graph-owned completion and visual inference attribution qualified

The focused-text and inference-accounting gaps recorded in the D-129/D-130
entries are now closed. `bridge.plan` stages `policy.text` with a focus point
as an explicit normalized tap tick, then emits the text on the next tick only
while the same focus remains (D-132); changing focus re-taps and wait/click/key
or unfocused text clears the stage. Graph runs now own terminal completion
(D-133): only `goal_met` can satisfy an operator assertion, so a pre-satisfied
assertion cannot credit an unrelated first action. Resolver results carry
gateway provider/model/usage/call-count/privacy evidence into
`AgentRun.InferenceCalls`, session summaries and route capture, leaving
semantic/anchor paths zero-inference (D-134).

Live qualification on the Moto G7: an image-only Chrome graph OCR'd `HELLO`,
tapped a focused input, typed `HELLO`, and passed with `goal_verified=true` in
10.35 s (session `9d0c5a70-a17c-46ec-9d6f-561342c3ce27`, run
`804fcb24-61a1-46ab-a760-b0040bc152aa`; 2 actions, 3 planner ticks, 2 OCR
executions, 0 inference calls; screenshot OCR confirmed the input value).
Re-running visual grounding after D-133/D-134 passed in 29.69 s with
`inference_calls=1` and recorded `locate.visual` evidence for `qwen3.5:4b`,
one provider call, 759/44 tokens and 19.998 s latency (session
`28034dfb-971b-4d50-b0f7-008171c58723`, run
`999c62bc-e352-4101-8f10-2ec83a3432b6`; 2 ticks, 1 tap).

Remaining gaps: provider/model selection remains gateway-owned; live graph
coverage is still concentrated on the Android fleet, so managed desktop and
native browser surfaces need direct live qualification; semantic/vision
fallback combinations across broader tasks remain open. Owner: Device Control
runtime/benchmark team.

### 2026-12-23 — Live detector.visual grounding implemented and live-qualified after local vision role fix

Live graphs now expose `detector.visual` (D-130), which resolves a
natural-language `target` or `from_goal` on a fresh frame through the
ai-gateway `locate.visual` resolver and returns logical coordinates, bbox,
bounds, confidence, provider/model and rung; unresolved/unavailable routes
return `found=false` with a bounded reason for graph fallback. Validation,
resolved-to-tap planning, unresolved fallback, reason propagation and an
end-to-end agent-loop/gateway-fixture path are tested and green. The initial
live attempt failed closed because the `locate.visual` Ollama candidate used
`qwen3-vl:4b`, whose thinking-only empty output exhausted its 512-token cap
under Ollama 0.30.10. Fixed by adding the scoped `vision.locate` resource role
(`qwen3.5:4b`, normalized_1000 coordinates, D-131) and pointing `locate.visual`
at it while leaving `vision.default` unchanged. After regeneration and gateway
restart, live Moto G7 session `ff069829-499e-467d-93a4-8c0cc44f2a9f` (agent run
`3fa64a98-c12f-4aa6-b71e-e711de8170ec`, session run
`d5c81b88-ffc9-44f8-b391-58cebf3afb64`) grounded the Settings icon in 8.13 s
(one gateway call, confidence 0.95), bridged a normalized tap and verified
`com.android.settings` foreground in 18.45 s with `goal_verified=true`.
Abrupt API-restart reattach of the managed local VLM was also live-qualified:
after SIGKILL of API pid 368202, supervisor pid 545946, llama-server pid 545999
and claim `clm-25e8f4ffee0d973cf602d44bfc99b0c1` survived; scenario stop/start
restored the API and status reattached the same pids/claim/context_size 4096;
chat completion returned `OK`, and stop removed processes/claim/state and
restored 4,501 MiB free GPU. Remaining gaps: provider/model selection stays
gateway-owned, `bridge.plan` rejects `policy.text` focus coordinates (one
typed plan per step), and broader live visual coverage across browser/desktop
and OCR/typing workflows remains. Owner: Device Control runtime/benchmark
team.
### 2026-12-23 — Pixel-only frame components shared with live session graphs and live-qualified

`api/internal/framegraph` now owns the pixel-only component vocabulary,
validators, algorithms and handlers reused by benchmark frame graphs and live
agent session graphs (D-129). Live graphs accept `observer.frame`,
`observer.ocr`, `detector.color|blob|gap`, `tracker.linear`,
`policy.reactive|tracker|control|text` and the typed `bridge.plan` adapter;
`AgentPlan` now carries normalized `point` coordinates for tap and text
actions, with control-owned leases, policy checks, execution and verification.
Live qualification: Moto G7 session `eea49a10-9bbd-4040-bcad-a0194b5ff9bb`
ran an image-only eight-node graph that detected the Settings icon with a blob
detector, bridged a click into a normalized tap and verified the Settings
foreground package on the next iteration; run
`5e458dd5-a2f1-479d-ab5c-218318936479` passed in 11,356 ms with one action
attempt/completion, one planner call and zero inference calls. Remaining gaps:
live API-restart reattach of the detached local VLM supervisor is still
helper-process tested rather than live-qualified; provider/model selection
remains gateway-owned; `bridge.plan` intentionally rejects `policy.text` focus
coordinates because one typed plan carries one step; and live visual graph
coverage beyond the pixel-bridge path should be expanded to browser/desktop
and OCR/typing workflows. Owner: Device Control runtime/benchmark team.

### 2026-12-23 — Local VLM live lifecycle qualified under contention; UI type-check green

`benchmark local-vlm start` now accepts bounded `context_size` (512–32768,
default 8192) across API/CLI/supervisor/status and passes it to llama-server
`-c` (D-128). Live qualification succeeded despite the default 4,600 MiB guard
and ~3.72 GiB shared-ledger window by explicitly requesting
`context_size=4096`, `min_free_gpu_mib=3400`: the server became healthy,
answered a direct chat completion, exposed supervisor/claim/context state, and
stopped cleanly with all resources released. The concurrent untracked
`SessionsPage.test.tsx` typing issue was fixed without changing behavior, and
full UI `tsc --noEmit` now passes. Remaining gaps at that point: live
API-restart reattach is still helper-process tested rather than live-qualified
and provider/model selection remains gateway-owned; shared live visual
detector/tracker graph components were delivered in D-129. Owner: Device
Control runtime/benchmark team.

### 2026-12-23 — Live agent graph runtime implemented and live-qualified

Live sessions now accept validated declarative agent graphs (D-127) over the
shared `agentgraph` engine with control-owned observation, policy, execution
and verification seams, per-node telemetry, and fail-closed validation. Live
qualification: experiment `de6cce56-f32e-45dc-9078-94e1cb6f4890` passed
`android-open-settings` with graph evidence and `direct_route_steps=0`;
decision `4866436d-f98f-4536-9170-6c0dc99f631b` exposed `runtime.graph`; a
route-bound session run applied it, verified Settings foreground and captured
feedback `a7fcf280-a325-48de-b8bd-c0d7d02f773c` (reward 1/regret 0). Remaining
gaps: live visual detector/tracker nodes are not yet shared between benchmark
frame graphs and session graphs, model/provider selection remains gateway-owned,
successful live local-VLM start/stop still depends on host VRAM capacity, and
the concurrent untracked `SessionsPage.test.tsx` type mismatch still blocks
full UI `type-check`. Owner: Device Control runtime/benchmark team.

### 2026-12-23 — Planner limits and navigation-memory runtime mapped and live-qualified

Route runtime vocabulary now covers per-run `planner_timeout_ms`,
`planner_max_output_tokens` and `navigation_memory` (`auto|disabled`) across
benchmarks, live sessions, CLI and Studio (D-126). Model/provider/backend/
endpoint/graph controller options remain fail-closed with explicit reasons
because the gateway owns provider/model selection (the live graph runtime gap
was closed by D-127). Live qualification: experiment `0aa575df-73aa-42e9-a16b-855e8d1e1705`
passed, decision `a9861344-a9e6-4453-ad52-9353b3bcd50e` exposed the full runtime,
route-bound session run applied it with verified Settings foreground and
captured feedback `b4f1ba15-686f-4cea-bfd3-21a8b6a60cd7` (reward 1/regret 0),
and Studio rendered Planner limits with zero browser errors. Remaining gaps:
declarative graph execution inside live agent sessions, model/provider selection
delegated to gateway roles, successful live local-VLM start/stop under host VRAM
contention, and the concurrent untracked `SessionsPage.test.tsx` type mismatch
blocking full UI `type-check`. Owner: Device Control runtime/benchmark team.

### 2026-12-23 — Studio live cancel/streaming and 11-task Android settings qualified

Studio `/benchmarks` now overlays live runner arm/trial state and provides
**Cancel experiment** for running rows (D-124). Headless Chrome verified
multi-arm progress polling and cancellation live with zero console/page
errors. Live Android benchmark coverage expanded to 11 Settings tasks (D-125);
all 11 passed live on the Moto G7 with independent top-bar page-title proof
(experiment `671d479e-ace1-4bdc-803f-327c72b86ce1`). Operational note: the
Moto device needed its installed `com.vrooli.devicecontrol.capture` APK
refreshed and its `SemanticAccessibilityService` enabled for the persistent
fast semantic channel; with the service disabled, `uiautomator dump` on this
device intermittently failed with `ERROR: could not get idle state`. Remaining
gaps: model/provider/graph runtime mappings, live local-VLM start/stop under
host VRAM contention, and the concurrent untracked `SessionsPage.test.tsx` type
mismatch blocking full UI `type-check`. Owner: Studio UI/runtime and Device
Control runtime teams.

### 2026-12-23 — Studio playground iframe framing fixed; live qualification continues

Live `/benchmarks` browser qualification found the embedded playground iframe
blocked by the API-wide `X-Frame-Options: DENY`. The playground HTML now sets
`SAMEORIGIN` plus CSP `frame-ancestors 'self'`, and headless Chrome loads the
reaction-time fixture inside Studio with zero errors (D-123). The persisted
Android route decision's Run selected config control also completed a live
experiment and captured feedback from Studio. Remaining gaps: exercise more
route/streaming states under live browser interaction (cancellation, multi-arm
running updates), broader live device tasks beyond Settings, model/provider/
graph runtime mappings, and the concurrent untracked `SessionsPage.test.tsx`
type mismatch blocking full UI `type-check`. Owner: Studio UI/runtime team.

### 2026-12-23 — Settings page evidence and failed-trial scoring corrected

Live Android settings tasks now cover Wi‑Fi, Display and Accessibility with
top action-bar page-title verification; Unicode hyphen labels normalize and
clipped unrelated labels no longer invalidate intact title evidence (D-121).
Four live tasks passed on the Moto G7 (3,908–6,477 ms; experiment `475db0ed-1a27-4253-82e2-7ad94aed868e`). Live qualification also
exposed that failed trials were contributing metrics to target-met/winner
scoring; metric statistics and target eligibility now use passed trials only,
with mixed pass/fail arms prevented from meeting target (D-122). Remaining
gaps: broader live device task catalog beyond Settings, model/provider/graph
runtime mappings, Studio live browser interaction qualification, and the
concurrent untracked `SessionsPage.test.tsx` type mismatch blocking full UI
`type-check`. Owner: Device Control runtime/benchmark team.

### 2026-12-23 — Local VLM supervisor owns process/claim across API restarts

`device-control benchmark local-vlm` now launches a detached supervisor that
owns the shared-capacity VRAM claim and CUDA llama-server for the server's
lifetime; the API reattaches through a private Unix socket after restart and
stops both through the supervisor or process-group fallback (D-120). Live
under current GPU contention the ledger refused startup through the real API
binary supervisor mode and left no state, socket, claim or process. Remaining
qualification gap: a successful live start/stop still needs a window with
~4.5 GiB free VRAM; the host currently has ~3.66 GiB free against active
Ollama/reranker/kokoro claims. Owner: Device Control model lifecycle.

### 2026-12-23 — Live device benchmarks and telemetry-derived route metrics implemented

`agent-session` controllers now execute declared live device tasks through
Device Control's bounded agent runtime, and route capture auto-derives metrics
declared with a telemetry source (D-118). Live-qualified on the Moto G7:
`android-open-settings` passed in 4,471 ms; route-run passed in 4,559 ms and
captured feedback; a route-bound session applied the selected runtime, verified
foreground Settings, derived `wall_ms=4753` without a manual metric and
recorded reward 1. Remaining gaps: broader live task catalog, model/provider/
graph runtime mapping, cross-workload GPU arbitration, Studio live browser
interaction qualification, and the concurrent untracked
`SessionsPage.test.tsx` type mismatch blocking full UI `type-check`. Owner:
Device Control runtime/benchmark team.

### 2026-12-23 — Route runtime applies to live sessions with fail-closed mapping

Route-bound agent-session runs now resolve and apply the selected controller's
typed runtime (`planning_mode`, `observation_preference`, `max_iterations`,
`max_duration_ms`) before any session mutation, reject explicit conflicts, and
record the effective runtime (D-117). Benchmark-only controller kinds fail
closed with `route_runtime_not_applicable` and route decisions expose
`runtime`/`runtime_error`. Tests and live fail-closed verification pass.
Remaining gaps: no real benchmark runner executes the declared `agent-session`
controller yet, so a live successful route-selected session cannot be
qualified from benchmark evidence; model/provider/graph runtime settings are
not mapped; Studio deployability display lacks live browser interaction
qualification; full UI `type-check` still blocked by concurrent
`SessionsPage.test.tsx` mismatch. Owner: benchmark runner + agent runtime.

### 2026-12-23 — Studio routing and offline evidence visibility added

The `/benchmarks` page now shows adaptive router state, recent route decisions
with one-click selected-configuration runs, route feedback receipts, and
recent replays/simulations (D-116). Unit tests, affected-file lint and
production build pass. Remaining gap: live browser interaction qualification
of the new controls and streaming experiment updates; a concurrent untracked
`SessionsPage.test.tsx` type mismatch also blocks the full repository
`pnpm type-check` until its owner resolves it. Owner: Studio UI qualification.

### 2026-12-23 — Route-bound benchmark execution closes selection-to-feedback

A persisted route decision can now run its selected benchmark controller and
context through the ordinary experiment engine and auto-record D-102 feedback
without duplicate training evidence (D-115), live verified on a simulated
`2048` arm. Remaining gap: live flow/session execution (D-114) still relies on
the caller applying the selected configuration; Studio visibility for route
runs/feedback and cross-workload GPU arbitration are open. Owner: Device
Control execution/runtime integration.

### 2026-12-23 — Automatic route capture wired for flows and sessions

Live flows and agent-session runs can now bind a persisted router decision
before execution and capture completion telemetry automatically (D-114), with
idempotent source lineage and fail-closed unknown decisions. Live verified on a
Moto G7 DPAD flow with automatic feedback and updated router state. Remaining
gaps: the caller still applies the selected controller configuration to live
sessions/flows, benchmark score discovery is manual (the task harness supplies
`route.metric`), and Studio capture visibility/projectors remain open.

### 2026-12-23 — Local GPU VLM server lifecycle managed

Device Control now auto-discovers, preflights, launches, health-checks,
reports and stops the local CUDA `llama-server` (D-113), closing the
operator-launched gap from D-112. Live managed start/status/stop and 3/3 VLM
point trials passed with 2.58–2.78 targets/sec. Remaining gap: GPU-memory
arbitration with other local workloads; start fails closed when free memory is
below the configured minimum (4,600 MiB default). Owner: shared model/GPU
resource management.

### 2026-12-23 — GPU VLM throughput unblocked via OpenAI-compatible llama-server

Device Control now supports `backend: openai` for local OpenAI-compatible
`llama-server` in addition to Ollama (D-112). Launching the installed
`lib/ollama/llama-server` directly with Ollama's CUDA backend and
`--jinja --reasoning off --reasoning-budget 0` loaded the projector on GPU
(bypassing Ollama's 10 GiB free-VRAM `--no-mmproj-offload` guard when the host
has enough free VRAM) and qualified live: reaction-time presence 3/3 at median
275 ms and aim-trainer point mode 10/0 at 2.55–3.79 targets/sec (~20× faster
than CPU Ollama). Remaining gap: the direct GPU server is operator-launched
and needs GPU headroom; integrating model-server supervision/lifecycle and
GPU-memory arbitration into the shared model resource remains follow-up.
Owner: model/GPU resource management + Device Control operations.

### 2026-12-23 — Moving-target control closed beyond Pong

Dino and Flappy now run pixel-only continuous-control graphs with
`detector.blob` selection, `detector.gap`, directional/range `policy.control`
and actuator prediction (D-111). Live 3/3 trials each solved 6/6 obstacles with
zero node errors/inference (Dino 5.6–5.9 s, Flappy 9.9–10.6 s). The earlier
gap in continuous fixtures beyond Pong is closed. Remaining moving-target work:
richer tracker/occlusion filters and further fixtures; owner Device Control.

### 2026-12-23 — VLM point grounding and refinement live

`detector.vlm` now normalizes frames to 800×600, interprets 0–1000 normalized
model grounding, supports thinking control and optional pixel refinement
(D-110). Live: qwen3.5:4b reaction presence succeeded at 14.42 s; aim-trainer
VLM point mode achieved 10 hits / 0 misses, accuracy 1.0, 10 calls, 5,900/219
tokens, zero node errors in 81.9 s. The remaining VLM blocker is throughput:
Ollama runs the vision projector without GPU offload, so qwen3.5 takes ~7–8 s
and qwen3-vl ~20 s per unique image. What clears it: GPU mmproj offload or a
faster local vision backend; continuous VLM loops also need other
moving-target fixtures and richer tracking. Owner: Device Control/Ollama
resource configuration.

### 2026-12-23 — VLM detector and slow-model timeout budget

`detector.vlm` now integrates local Ollama vision models into live frame graphs
and per-controller `trial_timeout_ms` allows slow models to complete honestly
(D-109). Live reaction-time VLM graph with `qwen3-vl:4b` succeeded: 1 click, 2
ticks, 3 model calls, 3,640/270 tokens, zero node errors, 30,352 ms reaction.
The dominant blocker is infrastructure: Ollama runs the vision projector with
`--no-mmproj-offload` and a 1024 image-token minimum; direct visual requests at
800x600, 400x300 and 320x240 each took ~20.4 s on this host, and the default
15 s trial timeout produced two honest zero-action timeouts before the 90 s
override. What clears it: enable GPU projector offload (`--mmproj-offload` /
appropriate Ollama vision config) or select a lighter vision backend, then
requalify. VLM point mode also still needs live moving-target qualification.
Owner: Device Control/Ollama resource configuration; closure needs vision
projector offload and a live point-mode trial.

### 2026-12-23 — Continuous keyboard control and live pong prediction

Dual blob/tracker chains plus `policy.control` and canonical key actions are
live on `pong` (D-108): the frame graph with `horizon_ms=100` returned 10/10
serves (100%) over 1,592 zero-error ticks and 321 key actions in 19.2 s with
zero inference calls. What remains: VLM observer components, richer
tracker/occlusion handling and other continuous fixtures (Dino/Flappy). Owner:
Device Control; closure needs VLM components and broader moving-target
fixtures.

### 2026-12-23 — OCR perception and typed-action graphs

`observer.ocr` and `policy.text` plus the canonical frame `text` action are now
live on `typing-test` (D-107). Across seeds 1–4 the pixel-only graph read every
sentence at accuracy 1.0, one tick/2 actions, zero errors and zero inference
calls, with OCR taking 111–114 ms per frame. What remains: VLM observer/policy
graph components, OCR confidence-driven retry/word-box target selection, and
moving-target prediction qualification. Owner: Device Control; closure needs
VLM components and moving-target fixtures.

### 2026-12-23 — Blob detection, tracking and structural graph search

Pixel-only `aim-trainer` graphs now use `detector.blob` → `tracker.linear` →
`policy.tracker` (D-105). Live: 10 hits / 0 misses, 13.46 targets/sec, 0.78 s,
zero node errors and zero inference calls. An unthrottled run exposed stale
frames (10 hits / 48 misses, accuracy 0.172); explicit `cooldown_ms=80` fixed
the live loop without hardcoding a sleep in the policy. Structural graph search
variants (D-106) now add/remove/rewire graph nodes declaratively; live
`aim-visual-structural` compared direct (13.34 targets/s) and tracked (13.26
targets/s) topologies, both 10/0, and selected the direct variant. What remains:
OCR/VLM observer components, moving-target fixtures exercising prediction live
(pong/runners/Dino), richer tracking/occlusion filters, automatic node-config
synthesis and cross-graph factorial composition. Owner: Device Control; closure
needs OCR/VLM observers and moving-target frame qualification.

### 2026-12-23 — Visual frame graph components

`graph-browser` can now run pixel-grounded frame graphs with `observer.frame`,
declarative `detector.color` and `policy.reactive` for reaction-time and
whack-a-mole (D-104). Live on the restarted scenario: reaction-time graph
measured 62.6 ms over 113 zero-error ticks with one click and zero inference
calls; whack-a-mole graph reached 9 hits / 0 misses, 6.44 hits/sec over 151
zero-error ticks and 1.61 s wall. Visual frame graphs now include
blob detection and linear tracking (D-105), structural graph search variants
(D-106), OCR/text actions (D-107), continuous keyboard control with live pong
prediction (D-108) and VLM detection with slow-model timeout overrides (D-109);
what remains: vision projector offload, live point-mode qualification, broader
moving-target fixtures, richer tracking filters and geometry beyond declared
regions/offsets. Owner: Device Control/Ollama; closure needs projector offload
and broader moving-target fixtures.

### 2026-12-23 — Graph-level architecture search

Search dimensions can now target nested controller options with
`SearchDimension.path` (D-103), covering graph node config, router guards,
defaults and node types while deep-copying the base graph, validating paths and
recording paths in the optimization summary. Live on the restarted scenario:
`cascade-guard-live-warm` varied the cascade router guard on `2048`
(`max_moves=2`, local `mistral-nemo`): both arms metric 4; guard `true` skipped
`policy.ollama` on 2 ticks (0 calls/tokens, 159 ms), guard `false` executed it
twice (2 calls, 201/12 tokens, 654 ms); winner `cascade-001`. Visual frame/color graph components then landed (D-104);
what remains: OCR/VLM observers and continuous-control graph components,
structural graph add/remove mutations and graph-aware search operators beyond
scalar parameter paths. Owner: Device Control; closure needs additional graph
components and structural search operators.

### 2026-12-23 — Held-out router-gap evaluation

Declarative catalog `task_sets` now split stored experiment evidence into
training and held-out tasks by context selectors (`train`, `holdout`, optional
`benchmarks` and `strip_context_keys`), with held-out membership always
excluded from training (D-099). Declared router policies `global`,
`context-exact`, `context-nearest` (Jaccard context similarity), `rules`
(ordered `when`/`config_key`) and non-deployable `oracle` are evaluated against
the best eligible measured configuration on each held-out `(benchmark, context)`
task under the same hard constraints, reporting coverage, unrouted/uncovered/
constraint-violation counts and mean/max metric and relative gaps; results
persist at `/api/v1/benchmarks/route-evaluations` with CLI `benchmark
evaluate-router|router-evaluations|router-evaluation`. Live on the restarted
scenario: matched simulated-policy `2048` experiments (`max_moves=40` metric 32
vs `max_moves=120` metric 128) on training (`linux/chromium`, `windows/edge`,
split=train) and held-out (`linux/chromium`, `macos/safari`, split=holdout)
contexts; `simulated-context-holdout-v1` evaluated 2 training / 2 holdout
experiments / 2 tasks, `global`/`context-exact`/`context-nearest`/`oracle` all
selected the held-out winner (gap 0, optimal 1.0), a declared `rules` policy
selecting the smaller config reported mean gap 96 / mean relative 0.75 / max
relative 0.75 while its oracle stayed 0; CLI+HTTP+evaluation+persistence took
19 ms. Runtime policy application followed (D-100):
`POST /api/v1/benchmarks/{benchmark}/route-policy` / CLI `benchmark
route-policy` applies `global`, `context-exact`, `context-nearest` or `rules`
to a target context using shared training isolation, refusing `oracle`; live
on the same evidence it routed linux/chromium via `context-nearest` to
`sim-large` in 0.08 s, routed rules-selected `sim-small` to median 32, and
returned `routed:false` for an impossible kind constraint. Learned router
policies then landed (D-101): `context-tree` and `context-linucb` fit bounded
models from training tasks with normalized metric reward and strict option
validation, returning inspectable `models`/`model` metadata; live default
evaluation ran six policies in 0.08 s with both learned policies selecting the
held-out winner gap 0, and `route-policy` returned fitted tree/LinUCB models in
0.02 s each. Live router feedback then landed (D-102): decisions persist with
`decision_id`, feedback records normalized reward/regret/gaps, learned models
refit with successful measured outcomes in scoped training evidence, and
`router-state` reports cumulative regret plus recent drift; live ten-outcome
qualification showed regret 0.75 -> 0 and `drift=improving`, with a refitted
LinUCB model returned in 0.02 s. What remains: richer hybrid/feature-expansion
contextual models, automatic outcome capture from live sessions/flows and
broader physical-target qualification. Owner: Device Control; closure needs
richer adaptive models, live outcome hooks and additional target hardware.

### 2026-12-23 — Offline observation replay

Observation traces can now be recorded from `scripted-browser` on
`reaction-time`/`whack-a-mole` frames (`record_trace=true`), and from
`scripted-browser`/`graph-browser`/`ollama-browser` on turn-based `2048` and
`minesweeper` states, persisted durably and scored offline through the operator
API and CLI without contacting a browser or device endpoint. Frame traces are
bounded per-label reservoirs (up to 32 JPEG frames with phase/oracle
label/SHA-256) scored by `green-target`/`brown-mole` detectors with
accuracy/precision/recall and decision latency; state traces store up to 512
ordered state+action entries scored by `heuristic-2048`/`deduction-minesweeper`
policies with action agreement and decision latency. Live on the restarted
scenario: reaction-time recorded 22/121 frames (green-target 2.77 ms mean /
4.03 ms p95), whack-a-mole recorded 29/106 frames (brown-mole 2.42 ms mean /
2.97 ms p95), and a 12-move 2048 trial recorded 12 state entries replayed by
`heuristic-2048` with 12/12 action agreement at 4.96 ms mean / 6.49 ms p95;
cross-source requests fail closed with HTTP 400. Ollama model policies can also
be replayed offline over recorded state traces (`{"model":{"id":...,"options":{
...}}}` / CLI `--model`): the policy probes `/api/tags`, sends each recorded
state plus recorded action history, validates JSON actions with one corrective
retry, and reports model/prompt/history, tokens, calls, agreement and latency.
Live on local `mistral-nemo:12b-instruct-q4km` over a 3-state 2048 trace:
guided/history=1 scored 3 decisions with 0 errors, 1/3 agreement, 353 input/18
output tokens and 12.6 s mean latency including one cold load (p95 36.9 s); warm
`--prompt-style direct --history 0` via CLI scored 3 decisions at 271 ms mean
latency. Frame traces can also replay an Ollama vision detector via the same
`model` declaration (prompt asks for `{"positive": bool}` with one corrective
retry; results carry `model_errors`, confusion counts, tokens and latency).
Live on local `qwen3-vl:4b` over a 10-frame reaction-time trace (1 ready, 9
waiting): a 24-token cap exhausted the thinking model's budget and produced 10
model errors; with `max_tokens=256`, replay scored 10/10 frames with 1.0
accuracy/precision/recall at 955 ms mean latency (API, 12,321/66 tokens) and
843 ms mean (warm CLI, 12,020/84 tokens). Declared agent graphs can replay
offline over recorded states too (`graphs: [{id, spec, options}]` / CLI
`--graph <yaml|json>`): each state runs through the real graph handlers with a
recording executor and `memory.recent` reading recorded actions, reporting
action agreement plus per-node executions/skips/errors/duration/calls/tokens.
Live on a 4-state 2048 trace: the heuristic graph scored 4/4 action agreement
at 6.41 ms mean / 7.39 ms p95, 4 ticks and 5 nodes with zero errors; CLI graph
replay repeated 4/4 at 5.74 ms mean. Trace hooks and deterministic replay
policies now cover all remaining turn-based fixtures too: live scripted trials
on `snake` (43/43 agreement, 20 max length), `pong` (512/512, bounded trace cap
exercised, 100% return), `tetris` (53/53, 3 lines), `chrome-dino` (77/77, 770
points), `flappy-bird` (19/19), and `rhythm` (8/8, 8.52 ms timing error) all
replayed at 1.0 action agreement with zero errors. Closed-loop deterministic
simulation now covers all eight turn-based fixtures through `/api/v1/benchmarks/simulations`,
CLI `benchmark simulate`, and the `simulated-policy` experiment controller
(D-096); recorded state traces now persist the fixture seed so trace action
replay can rebuild the model and report state agreement/divergence. Live
qualification on the restarted scenario: `heuristic-2048` over seeds 1-3 hit
median 256 in 250 steps each with 3.50 ms mean decision latency; a live
241-entry 2048 trace (seed 108057) replayed 241/241 states at 1.0 agreement
with matching metric 512/outcome, and a live minesweeper trace matched 2/2
states and metric 0.0185; simulated-policy experiments screened `max_moves` 5
vs 10 arms offline with medians 8 vs 16 and no browser. That trace replay also
caught and fixed two live 2048 fixture bugs (D-097): `anyMove()` slid the board
while probing legal moves and ArrowDown double-reversed columns. The prior
Android screen-sleep verification anomaly is also fixed (D-098), and held-out
task sets/router-gap evaluation are implemented (D-099). What remains: runtime
application of evaluated policies/richer learned routers and additional
physical-device qualification beyond the Moto G7 session/projector path;
recorded frame labels reflect fixture logical state at capture time, so browser
compositor lag appears honestly as detector-label disagreement (reaction-time
green-target accuracy 0.77, whack-a-mole brown-mole 0.72 on these live
samples). Owner: Device Control; closure needs richer adaptive feature models,
automatic live outcome capture and additional target hardware.

### 2026-12-23 — Persistent interactive sessions

Interactive agent sessions now retain goal/context, switchable observation
selection, coordinate-free action batches, steering, pause/resume/takeover/
release/cancel, replayable events and durable snapshots across API restart with
an explicit `expected_revision` stale-action protocol and suspended restore
(D-087, D-088). A delegated `run` triggers the bounded agent loop in the
background, waits through pause, interrupts on takeover/cancel and consumes
steering at iteration boundaries; compact projections now cover state,
semantics, logs, property, console, network and screenshot. Studio `/sessions`
creates sessions, shows observations, steering and run summaries, executes
batches at the current revision, and controls pause/resume/takeover/release/
cancel and dry runs. Live physical qualification on the wireless Moto G7 (`android-6affcac615a281a2`,
Android 10) now covers state, semantics, logs and coordinate-free actions: a
session created with `state,semantics,screenshot` returned state (foreground
`com.android.chrome`, 1080x2270, battery/charging, lock/screen state),
uiautomator semantics (7 actionable controls while the lock screen was on),
and exact-package logs (8 lines); screenshot was honestly unavailable while
the screen was off/locked, and `property` reported that the transport has no
property reader. A `screen`/`wake` session action passed under one lease, state
showed screen on, steering was retained, pause/resume toggled state, and cancel
ended the session with monotonic events. Per-modality observe timings on the
same device (screen off): state 1.10 s, logs 134 ms, semantics 1.64 s,
screenshot 1.87 s honest unavailable. The earlier session `screen`/`sleep`
verification anomaly is fixed (D-098): the Moto G7 reports
`mWakefulness=Dozing` immediately after `KEYCODE_SLEEP` while
`Display Power: state=ON` lingers ~8.4 s during doze, and the old parser
prioritized that ON line until past the 5 s window. `screenState` now treats
wakefulness as authoritative (Asleep/Dozing/Quiescent off; Dreaming only with
positive interactive-display evidence for Android TV ambient mode), and screen
transitions use the narrow `ScreenStateReader` (`dumpsys power` + keyguard)
instead of full `ReadState` diagnostics. Live on the restarted scenario:
direct sleep verified in 3.0 s (`on` -> `off`, matching/verified) and wake in
2.9 s; session actions `screen`/`wake`, `screen`/`sleep`, `screen`/`wake` all
passed (~3 s each) and `observe state` reported `on`. What remains: add
`recording`/`sensor`/`performance` projectors or keep honest `not_projected`,
and delegated runs still use the existing planner routes rather than
session-specific decomposition or voice input. Owner: Device Control; closure
needs richer delegation and projector coverage.

### 2026-12-23 — Composable graph runtime and contextual routing

`internal/agentgraph` and the `graph-browser` controller now execute declared
agent architectures over the turn-based fixtures with per-node telemetry, and
experiment/route evidence can be scoped by declared `context` key/value pairs
(D-086). Graph-level search-space dimensions (D-103) and visual frame/color
graph components (D-104), blob detection/linear tracking (D-105) and structural
graph search variants (D-106) are implemented; graph components now cover frame
visual pipelines, tracking and turn-based fixtures, while OCR/VLM observers and
moving-target prediction qualification remain open; contextual routing has task sets, gap
evaluation, runtime policy application, learned routers and live feedback
(D-099–D-102); offline replay and live physical-device session qualification
remain (multi-worker experiment execution is implemented). Owner: Device
Control; closure needs OCR/VLM and continuous-control graph components.

### 2026-12-23 — Benchmark coverage and model controllers

The twelve local playground fixtures are live and all eight external suites are
declared honestly as `requires_setup` with an implemented `external-command`
executor (D-080, D-081). `ollama-browser` now provides a local-model controller
for turn-based fixtures (`2048`, `minesweeper`) with Gate probing, validated
JSON actions, `max_moves` budget, and inference/token accounting (D-084). Search spaces, measured-evidence routing with hard constraints and gap-to-best
reporting, `prompt_style`/`history` model options and the Studio Benchmarks page
are now implemented (D-085). What remains: configure and live-qualify at least
one external adapter per suite cohort on controlled fixtures; extend
model/prompt/graph controller coverage to more fixtures and vision/reactive
policies (or a configurable graph runtime on top of the component registry);
add turn-based recorded-state replay and model-backed perception detectors; add in-page search-space authoring. Owner:
Device Control; closure needs adapter setup/qualification assets and further
graph-controller/test infrastructure.

### 2026-12-17 — Placement inventory and remote transport

Placement resolves a declared substrate requirement against a Bridge-backed inventory: `NodeRegistryService.ListNodes` supplies fleet nodes, and the projection maps the node's operating system, online state, and any substrate the node agent reported ready (`SubstrateObservations` in the Bridge agent, capability id `substrate`). The local host and the node agent probe the same facts through the shared `substrate` package, including `windows-whpx` (via `WHvGetCapability`) on Windows, `linux-kvm` / `android-container` / `wine` on Linux and `macos-host` on macOS.

A non-desktop transport now runs over the lane. A device reachable only through a trusted node routes its state read, direct actuation, screenshot/recording capture, multi-step flows, human/agent workspace native input (tap, swipe, key, text, media, property, controller hold/clear), workspace frame observation/live batches and turn handoff to the host node through the Bridge dispatch gate (D-033, D-034, D-065, D-068, D-069). The node resolves the control plane's cross-node serial or Bridge id to its own inventory row, confirms the reach record with Bridge, and rechecks it across flow steps; produced artifacts, frame bundles and flow evidence return through Bridge references with bundle bounds/digests verified before use. Workspace surfaces project the node's declared actions (including frame/frame-stream only when the node declares screenshot observation) through the node-scoped `device describe` read, cached briefly against inventory polling; a control-plane viewer session owns and renews its observation lease across a persistent Bridge session media byte stream (D-077), with bounded frame batches retained for stills and fallback. Guests run on placement-selected nodes through a persistent routed session with observed liveness (D-073, D-074), and Windows/macOS guest runtimes are compile-verified. What remains: live Windows/macOS guest qualification, published external release artifacts (media pins and signed bundles), and physical TV playback/capture qualification. Owner: Device Control with Bridge and the Android SDK resource; closure needs target hardware and external artifact approval.

### 2026-12-17 — Commercial admission

A local check and a synthetic purchase establish that the result can be delivered. They leave live-value reconciliation, deployment trust, provider billing and real public egress isolation unverified. Keep [hosted admission](../../verification/RELEASE.md) closed until Compute Manager, the worker, Commerce and Treasury agree on the approved deployment, exact limits and customer recovery path. A failed application can still be a delivered evaluation. A worker that never starts cannot.

### 2026-12-17 — Real accounts and devices

A private Chrome fixture can prove tab sharing, expiry, extension restart and denial. Only an explicitly shared test tab can prove the installed extension on an operator’s machine. Credentials, provider consent and account selection stay with the person. Exercise [reconnect](../guides/connecting-a-device.md) with a disposable profile before involving a personal account.

The Android emulator, a simulated Apple target and Linux test displays leave gaps in physical coverage. Verify a signed companion on the approved macOS login, native Windows controls, the intended physical Android and iOS hardware, and an authorized television or speaker. A receiver key pinned when selected can prove continuity on reconnect. It cannot attest the manufacturer or establish that the initial choice was correct. Exercise the affected transport, screen state and immediate revocation on each actual target.

### 2026-12-17 — Inference and specialist checks

Keep AI-assisted evaluation optional. Compare against a held-out task set with expected results, time, failure classifications, human interventions and measured cost before advertising measured task success. Confirm the signed principal, credit authority and provider route for each paid inference path. An absent evaluator must remain visible in the report. A required check cannot silently become advisory. See [integrations](../concepts/INTEGRATIONS.md).

### 2026-12-17 — Recovery and retained evidence

The original local migration found pre-existing missing files and separately hosted project roots. Record unavailable evidence explicitly. Preserve quarantined historical usage deliveries for accounting review without replaying them. Verify each installation with the [recovery procedure](../operations/RECOVERY.md), including a retained start. A new backup cannot recreate an absent original.

### 2026-12-17 — Release coverage

Use [targeted acceptance](TESTING.md) and [the performance procedure](PERFORMANCE.md) to classify failures. A successful Linux package, a single long reconnect and a local emulator journey do not establish fleet-wide latency or availability. Retain the operating system, driver and target, number of samples, environment and measured result with each claim.

### 2026-12-22 — Android observation and cross-surface agent loop

Input delivery now clears the 10 actions/s target for a 30-key flow on the Moto
G7 (D-079), but observation remains the next bottleneck: a bounded
`uiautomator dump` took about 1.66 s on the same device, and no persistent
semantics or accessibility stream is qualified there. Browser and desktop input
already have their own paths. The agent-facing `device-control.capabilities` and
`device-control.run-goal` programs now run after the manifest binding,
response-shape and transport-selection fixes. What remains: qualify the
persistent input bridge on the TV and the rest of the physical fleet, add a
comparable fast observation channel, and measure complete observe→decide→act
loops (including decision models) on matched tasks. Owner: Device Control;
closure needs on-target qualification and paired task measurements.

### 2026-12-22 — On-device Android SQLite authority

Android governed SQLite writes and bounded queries execute on the device
through the pinned source-built helper dex
(`api/strategy/androidadb/appdatahelper`) run as the app UID via `run-as` and
`app_process` (D-066, D-067). It is live-qualified on the Moto G7 (Android
10/API 29, arm64-v8a) for single-statement writes, DDL/DML migrations,
expected-changes rollback, failing-migration rollback, WAL checkpointing, a
34.6 MiB write under the elevated bound, and bounded SELECT/WITH queries
including WAL reads and a 34.6 MiB database at default bounds with no host
snapshot. Desktop governed queries and writes now use the desktop helper's own
SQLite engine too (D-070): queries report `query_authority: "on-device"`, and
writes create a consistent `VACUUM INTO` pre-write backup then run one live
transaction with pre-commit integrity verification and report
`write_authority: "on-device"`; no snapshot copy or file replacement remains.
Android helper staging now uses a read-only (0400) dex inside app data so
Android 14+ accepts `app_process` loading; the full contract is qualified on
API 36 x86_64 and existing API 29 arm64-v8a, with an API 30 armeabi-v7a
physical TV bounded query verified before that device dropped off the network.
Android 4.4.2/API 19 Dalvik cannot load the raw app-data dex because it cannot
write `/data/dalvik-cache` or find a valid odex; supporting it requires a
signed helper APK packaging or precompiled odex decision. What remains:
complete the physical TV write contract after reconnect, qualify
`app_process`/desktop live SQLite behavior on macOS/Windows helper backends,
and decide signed helper distribution. Owner: Device Control; closure needs a
physical TV reconnect, platform helper qualification and a packaging/signing
decision for API 19 or explicit non-support.

### 2026-12-22 — Remote live media session ownership

Remote live frames and H.264 now use a persistent node-side capture session
opened under the control plane's observation lease (D-072): the node captures
continuously under its normal workspace display guard, renews its local
observation session only after each Bridge-confirmed pull, returns bounded
latest-frame or ordered H.264 bundles with explicit stale continuations, and
stops capture on lease release, expiry, idleness or failure. Remote surfaces
advertise `h264-stream` only when the node transport declares that live channel
from its adapter interfaces. The delivery gap recorded here (bounded Bridge
pull cadence) was closed by the persistent session byte stream in D-077; routed
guest placement was closed by D-073/D-074. What remains: physical TV
playback/ADB-call qualification, licensed media pins and signed/bundled host
artifacts. Owner: Device Control with Bridge; closure needs physical hosting and
external release artifacts.

### 2026-12-22 — Routed Android guest session owner

Isolated Android guests now execute their placement plan (D-073). The node
hosts a persistent routed guest under a Bridge-confirmed reach, attaches its
adapter as an exact per-device strategy override so normal node verbs and the
D-072 persistent media lane serve it, and removes it on close, exit, five-minute
idle or thirty-minute lifetime. `StartGuest` tries a local provider first and
falls back to a trusted fleet node; rented/cloud candidates still require cost
consent. Studio/Agent `GuestPool` readiness and opening use this placed path.
Control-plane synthetic guest metadata and pool identities now survive a
control-plane restart with the reach credential held by the credential
authority (D-078); node-side guest processes still end with their node API
process by design. What remains: physical TV qualification, media redistribution
pins and signed/bundled host artifacts remain external. The node-guest
liveness/status probe was added in D-074, cross-platform runtimes in D-075,
persistent remote media in D-077, and metadata durability in D-078 (see the next
entries). Owner: Device Control with Bridge; closure needs on-target
qualification and external artifacts.

### 2026-12-22 — Routed Android guest liveness observation

The control plane no longer assumes a routed guest lives between operations
(D-074). The node's authenticated `guest status` probe returns structured
alive/not-found/closed/exited answers under a Bridge-confirmed reach without
refreshing the idle deadline; each synthetic remote guest is polled under a
short-lived reach, and reported loss or three consecutive unreachable probes
close the synthetic target and `Done` promptly. Explicit close and node watchdog
idle/lifetime bounds remain authoritative. The cross-platform
runtime paths for Windows WHPX and macOS HVF were implemented in D-075 and are
compile-verified, but live qualification on real Windows/macOS hosts remains.
What remains: Windows/macOS guest runtime live qualification and external
physical-TV/media-pin/signed-bundle qualification. Remote media moved to the
persistent Bridge session stream in D-077 and control-plane guest metadata
became durable in D-078. Owner: Device Control with Bridge and the Android SDK
resource; closure needs on-target runtime qualification and external artifact
qualification.

### 2026-12-22 — Cross-platform isolated Android guest runtime

`resource-android-sdk` now implements the isolated guest runtime for every
substrate declared by the shared model: Linux KVM, Windows WHPX and macOS HVF
(D-075). Launch plans and readiness come from `substrate.GuestKind()` rather
than a hard-coded Linux constant; AVD lifecycle locks work on Unix and Windows;
process-tree cleanup is platform-owned (Linux subreaper/process group, macOS
session process group, Windows kill-on-close job object); and isolated Windows
guests keep their private home plus the host-only system variables needed by
child processes. The resource suite passes on Linux, `avd-session --check`
reports ready live on this KVM host, and package/CLI artifacts compile for
Windows amd64, Darwin arm64 and Linux amd64. What remains: live boot/close
qualification on real Windows WHPX and macOS HVF hosts with an installed system
image. Owner: Android SDK resource with Device Control; closure needs on-target
guest qualification hardware.

### 2026-12-22 — Control-plane strategy-ID policy cleanup

Onboarding family, retained target kind reclassification, ADB target detection,
capture guidance, relation canonicalization and wireless-heal selection now read
declared transport kinds, and the wireless healer discovers the optional
`WirelessDebuggingController` capability instead of naming a strategy (D-076).
Protocol-specific identity/evidence and legacy retention paths still use IDs
where they encode claim semantics. Covered by the control/handler/surfaces
suites and a new optional-controller test. Remaining policy debt is limited to
those protocol-specific paths and external qualification gates.

### 2026-12-22 — Persistent remote media across Bridge

Remote live frames and H.264 now use the Bridge interactive-session byte
stream instead of a dispatch/artifact round trip per batch (D-077). The control
plane opens a `device-media` session under its observation lease, sends a typed
media-open command, validates incremental length-prefixed `mediabundle`
records while renewing lease/reach, and closes the node-local capture on exit;
the node agent runs the installed device-control CLI through an argv-only
adapter and forwards bytes unchanged. Bridge extends session deadlines on node
output and bound transports emit digest-only evidence rather than raw media
audit chunks. A first-record timeout or `device_media_unavailable` close falls
back to the bounded D-072 lane. What remains: physical TV playback/ADB-call
qualification, licensed redistributable media pins, signed/notarized
macOS/Windows bundles and live Windows/macOS guest qualification. Owner: Device
Control with Bridge; closure needs target qualification hardware and external
release artifacts.

### 2026-12-22 — Routed guest metadata persistence

Control-plane synthetic routed guests now survive an API restart (D-078).
`device_control_routed_guests` stores only reach/node/device identity, owner,
pool key, studio flag, launch plan, expiry and an optional exact agent-turn
binding; the Bridge reach token lives in the credential authority under an
opaque digest identity. `RestoreRemoteGuests` rebuilds the synthetic remote
target, reuses the stored token for liveness and close, re-establishes agent
turns, and drops expired or tokenless rows. `GuestPool.RestoreRoutedGuests`
reclaims Studio boot ids and Agent run slots; explicit close or reported loss
removes both the metadata row and token. Node-side guest processes remain owned
by the node API's provider stdin lifetime, so a node restart kills its guest and
the control-plane status probe reaps the synthetic target. What remains: live
Windows/macOS guest qualification, physical TV qualification, licensed media
pins and signed/notarized bundles. Owner: Device Control with Bridge; closure
needs target qualification hardware and external release artifacts.

## Prevent regression

Add a focused reproduction to the owning [boundary](SEAMS.md). Close an item when the next consumer can observe the corrected result. Record that change in [progress](PROGRESS.md) and revise the [decision log](DECISIONS.md) when the responsibility changes.
