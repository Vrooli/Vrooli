# Open qualification work

Record the observable gap, its owner and what would close it. Keep secrets, captured screens, machine identifiers and buyer data in the private receipt. Earlier experiments live in [the research archive](goal/device-control-maturity/archive/) and repository history.

## Entries

### 2026-12-26 — Shared-proto expect_text and direct agent-start resolution (D-175)

`device-control agent start --expect-text` now carries the visible-text
assertion over the shared Connect proto. Direct agent start also resolves
operator-owned browser targets/desktop through the same owner-scoped device
path as sessions, so a fresh `browser:<uuid>` works without a throwaway session.
Live agent `f02ad9f3-a436-43e9-a20c-e71f52d7f20e` on fresh target
`a779f060-32ed-5014-bb80-b57b5aeaba7b` completed 4/4 actions with
`goal_verified=true` and exact final outcome text. Proto verification and full
CLI suite pass; all changed API packages pass. The full API run has one
unrelated pre-existing `api/browser/services/workflow` secure-store test failure
on this host (`credential provider is not implemented on this host`).

### 2026-12-24 — Multi-step browser workflow verification (D-174)

The browser fixture now supports an independently verified three-part workflow:
select workspace, focus and type a note, save changes, then assert the exact
semantic outcome line. Live session `5c3d9e39-c33a-4852-8e37-2564364ad263`
run `34ba0219-309c-4e40-99fc-19607dcb6dca` completed in 5,045 ms with
`goal_verified=true`, 4/4 actions, and `Outcome: Team workspace saved with note
hello` independently observed. History fidelity, focus-before-type preconditions
and duplicate-text rejection each addressed observed failures rather than
fixture-specific branching. `rich-browser-planner-quality` experiment
`1b198964-13c5-41fb-b6a5-df80c006e2d4` re-qualified 10/10 on 3/3 trials.

D-174's temporary Connect proto `expect_text` and direct browser-target
resolution gaps were closed by D-175. Other gaps remain remote step-hook
batching (needs operator-granted `device-control:read` node plus
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`), upstream external adapters/setup,
and AI Gateway-owned provider/model swaps. Owner: Device Control runtime and
benchmark teams.

### 2026-12-24 — Verified browser selection outcome and stale-frame Flappy reliability (D-173)

The D-172 browser verification gap is closed: the declared rich browser fixture
now exposes a native listbox option (`aria-selected`), and the operator
`expect_selected` assertion produced `completed`/`goal_verified=true` live on a
managed browser target (session `ecca5fa0-e495-4565-911c-12a26c37c620`, run
`3c48e277-d209-4a33-bc0d-b5a344a97034`, 745 ms, chapter `goal-1 passed
operator-specified selected control "Team workspace" independently observed`).
The fixture benchmark now has 10 cases and re-qualified 3/3 trials at 10/10
(experiment `c743d5ed-08ad-4af2-867b-9e904cea7df9`, `plan_quality_rate=1.0`).

Flappy diagnostics showed managed-browser frames refresh every ~60 ms while the
controller ticks every ~11 ms. Repeated identical frames previously decayed
tracker velocity, and the old preset re-fired/missed flaps. `tracker.linear`
now ignores repeated frames within `stale_ms`, and the declared
`flappy-control-topology` base topology was retuned for the real cadence
(after_x 156, smoothing 1.0, horizon 40 ms, deadband 30 predicted, cooldown
80 ms). Live optimization experiment `5d6a5acd-6fd7-488c-b2e9-d360f41756c4`
passed 23/24 trials (7/8 arms 3/3; one arm 2/3); fresh confirmation
`88091974-e3a9-4c92-9b87-93d55878dbd3` passed 6/6 (median 6 obstacles, 9.9–10.3 s,
17–26 actions, zero cost) — 29/30 (~96.7%) overall versus ~80% baseline.
Residual risk: rare extreme gap transitions can still collide under capture
latency (1/24 optimization trial). Optional declarative lookahead primitives
were added (`detector.gap.skip`, `policy.control` third preview input with
`preview_bias`) and tested; the default preset remains two-tracker.

Open gaps unchanged: remote step-hook batching needs an operator-granted
`device-control:read` remote node plus `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`;
upstream external suites need operator adapters/setup; concrete remote
provider/model swaps stay AI Gateway-owned. Owner: Device Control runtime and
benchmark teams.

### 2026-12-24 — Interactive semantic fallback fix and declared rich browser planner benchmark (D-172)

The D-171 interactive browser run failure was traced to semantic-option
residency refusal (`ollaya` on CPU for `decide.local.accurate`) being treated as
a reason to capture a frame and escalate to `device-control.visual-plan`, which
hung for 30 s. Infrastructure refusals now fall through to the semantic planner
with no image escalation; only model-evaluated abstentions allow visual
fallback. Live agent and planner probe now share offered-step grounding
(no coordinate tap without a frame). Planner prompts add bounded deterministic
`visible_text` so results like `Status: saved` are visible, while an
action-goal completion invariant rejects premature `goal_met` before any action
with one bounded correction retry. Browser ref/geometry churn no longer breaks
snapshot-change detection. Session summaries surface the failed chapter error.

The rich browser world is now a declared reusable fixture and benchmark:
embedded `fixtures/rich-browser.html` served at
`/benchmarks/playground/fixture/rich-browser`, catalog benchmark
`rich-browser-planner-quality` (9 cases) and suite of the same id;
`ArchitectureRunner` opens/navigates/retires an isolated managed browser target
for fixture-backed benchmarks.

Evidence: full API/CLI suites pass. Live browser session
`e00dbb46-9cc7-40c4-91a6-5f6aea5be638` run
`8a8d4b68-7fdc-4f0a-840b-8f3acb095970`: 1/1 action completed in 1,776 ms,
`Status: saved` observed, `goal_met` on iteration 2 (honestly `unverified`
without terminal assertion). Benchmark experiment
`0c1bd26c-3fc0-452e-9877-eacce8bd513a`: 3/3 trials at 9/9 cases,
`plan_quality_rate=1.0`, `target_met`, no leftover targets. Regressions:
host-desktop planner-quality `45421f04-76a0-4b20-872a-7bee49c7f554` 1.0 (3/3,
27/27); model-switching `d648d600-76b3-48ff-be37-b797381f54e3` passed 1/1
(714 ms). Remaining: browser actions without terminal assertion stay
`unverified` until a selecting/checkable terminal control exists; Flappy
reliability (~80%), remote step-hook batching (`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`
+ trusted `device-control:read` node) and upstream external adapters remain as
in D-170/D-171. Owner: Device Control runtime and benchmark teams.

### 2026-12-24 — Rich-world planner prompt projection and false-completion fix (D-171)

Probing a real managed browser session with 9 semantics controls exposed that
local `qwen3.5:4b` returned `goal_met=true` for explicit semantic/text/key/wait
goals. Raw semantics elements, alphabetical JSON-schema property ordering and
wall-clock `observed_at` in the prompt were isolated as triggers. Planner
prompts now carry bounded structured `available_controls` objects and a
deterministic semantics summary (no raw element tree/timestamp), while ordered
schema properties keep action/value field semantics; full semantics remains in
runtime state for resolution and evidence.

Evidence: flow tests cover projection, caps, summary and schema order; full API
and CLI suites pass. Live browser target `672fccb8-9260-5590-a9ab-fec4ad7493e5`
with session `10669fbe-27f0-4ead-9a05-1e48691c989c` returned 7/7 correct plans
in one attempt: semantic-target Save changes/Account/Enable dark mode, text
hello, key Tab, wait, and goal_met completion (452–627 ms each). Host-desktop
`planner-decision-quality` experiment `ca51f096-c159-40e0-a56a-55325ba3dfe1`
remained 1.0 across 3/3 trials (27/27); model-switching experiment
`c7f2c9d1-1825-4e6d-a374-448f9666417e` passed 1/1 (6 actions, 809 ms,
planner/context verified). Remaining gaps: the rich browser planner checks are
probes against a local fixture page, not yet a declared reusable benchmark
fixture; an interactive `agent-session run` on this browser session failed
after 30,101 ms with 0 actions, `planner_calls=1`, `inference_calls=2`, which
exercises the separate semantic-option decision/fallback path and still needs
qualification. Flappy reliability (~80%), remote step-hook batching
(`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` + trusted `device-control:read`
node) and upstream external adapters remain as recorded in D-170. Owner:
Device Control runtime and benchmark teams.

### 2026-12-24 — Isolated-target VLM/continuous-control qualification and Flappy control preset (D-170)

VLM visual grounding and continuous-control graphs are now live-qualified on the
D-165 isolated worker path. Pong returned 100% over 391 actions, Dino scored
776, and local CUDA VLM reaction/aim graphs passed 3/3 each (median 225.2 ms
reaction; 2.81 targets/s aim) with zero node errors and clean server stop.
Repeated Flappy trials exposed real stochastic reliability variance: the
baseline passed 4/5, and a new declared `flappy-control-topology` optimization
space (8 candidates over deadband, horizon and cooldown) ran live over 2
workers; candidate deadband45/horizon40/cooldown50 passed 2/2 and stopped
`target_met`, but fresh confirmation still passed only 4/5. Parameter tuning
therefore did not eliminate the control-law/fixture-timing variance.

Evidence: catalog/graph-resolution tests pass and full API/CLI suites pass.
Live experiments: Pong `206c278b-e3eb-46cb-8da9-76658efd9947`, Dino
`a01f850c-c6c6-4732-a90c-b371366ce0cb`, Flappy baseline
`94a1b79f-56d0-42fa-ac31-93712433a0b0`, optimization
`054add5f-0ca0-4cc6-9996-d66e072fa614`, confirmation
`246eefee-0ed2-4763-ba00-485678d136fd`, VLM reaction
`d062795d-a7a1-4811-b7d9-29e6e254d4ff`, VLM aim
`79c3fb72-534e-4123-b227-b7d7d6892f30`. Remaining gaps: Flappy reliability
(~80%) needs a gravity-aware/bounded-flap control law or fixture timing review;
planner-quality cases for richer device worlds (semantics/semantic-target, text,
property/media, browser/Android) remain undeclared; concrete provider/model
swaps remain AI Gateway-owned; remote step-hook batching needs
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` and a trusted node with
`device-control:read`; upstream external benchmark adapters require operator
installation. Owner: Device Control runtime and benchmark teams.

### 2026-12-24 — Declarative planner contract and expanded decision-quality benchmark (D-169)

Planner semantic quality was still 0.5 on local `ollama/qwen3.5:4b` after D-168
because the static unconstrained schema and prose-only guidance let the model
invent undeclared step kinds, put a key in `action` instead of `value`, or omit
a requested wait duration. The planner contract is now generated from the
declared step kinds (`agentPlanSchema`: deduplicated `step_kind` enum plus field
descriptions) and the instruction includes bounded, route-derived contract
examples (`agentPlanInstruction`/`agentPlanExamples`), with strict validation
unchanged. The declared `planner-decision-quality` benchmark now has 9 cases:
Enter, Tab and Escape keys, 250 ms and 1.5 s (1500 ms) waits, untimed wait and
two completion cases.

Evidence: flow tests cover dynamic schema/example generation and validation of
every generator-produced example; full API and CLI suites pass. Live over
`host-desktop` with local `ollama/qwen3.5:4b`: original 4-case experiment
`14b38aa5-452c-4cae-a0ee-30ecc3a70cff` scored `plan_quality_rate=1.0` in 3/3
trials (12/12, 0 contract/semantic/gateway failures); expanded 9-case experiment
`7eb21cf8-d287-4e2b-847c-35b9dd8d9999` scored 1.0 in 3/3 trials (27/27, 9 calls
and 6,028/123 tokens per trial, 4,409–4,609 ms, stopped on `target_met`).
Direct probes for Tab, Escape, 1.5-second wait, untimed wait, completion and
normal goals validated in one attempt. Live model-switching experiment
`55eee0ec-6a51-4b36-b9c9-3ec740875df4` passed 1/1 (6 actions, 716 ms,
`planner_verified=true`, `planner_context_verified=true`, local-first).
Remaining gap: live planner-quality cases for richer device worlds
(semantics/semantic-target, text, property/media and browser/Android) are not
declared yet. Concrete provider/model swaps remain AI Gateway-owned; remote
step-hook batching needs configured `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`
and a trusted node with `device-control:read`; upstream external benchmark
adapters require operator installation. Owner: Device Control runtime and AI
Gateway teams.

### 2026-12-24 — Declarative live planner decision-quality benchmark (D-168)

Planner quality is now measured separately from contract validity through the
live-session-only `planner-quality` architecture harness /
`planner-decision-quality` benchmark. Declared catalog cases
(`architecture.cases`) specify a goal and expected `goal_met` or `step_kind`
plus optional accepted action/value sets; the harness probes each goal via
`ProbeArchitecturePlannerGoal` against the real session world and reports
`plan_quality_rate`, per-case plan/error/mismatch, observed state/semantics,
attempts, validation errors, calls, tokens, cost and latency. Reachable-gateway
contract failures after bounded retry are scored as zero-quality cases;
gateway/transport failures fail the trial closed.

Evidence: full API and CLI suites pass; tests cover catalog validation, harness
Gate requiring live transport/device, fake-backend semantic scoring, and
contract-vs-gateway failure separation. Live baseline over `host-desktop` with
local ollama/qwen3.5:4b, experiment `01548e79-3045-4cb8-af3c-f70e0c009908`,
scored 0.25 (1/4; 4 calls, 1,746/28 tokens, 1,697 ms). After clarifying the
planner instruction for wait/key action semantics and declared step kinds,
experiment `8c5ba5f2-9903-4bf5-93bc-8a3751f68cfa` scored 0.5 (2/4; settle-wait
and already-complete passed; explicit-enter returned malformed key after retry;
timed-wait omitted `250`; 5 calls, 2,527/67 tokens, 2,703 ms). Follow-up probes
kept one-attempt wait plans for Settings/back/settle goals and retry recovery
for "Type hello into the focused field"; "Press the Enter key" now fails
honestly on the key contract instead of returning `goal_met=true`. Live
model-switching experiment `fcaad60d-1e0a-45a2-90b3-f2df8fafa71e` passed 1/1
(6 actions, 851 ms, planner/context verified). Remaining
gap: improve key-value and numeric-wait instruction following against this
metric, then rerun; concrete provider/model swaps remain AI Gateway-owned;
remote step-hook batching needs `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` and a
trusted node with `device-control:read`; upstream external adapters require
operator installation. Owner: Device Control runtime and AI Gateway teams.

### 2026-12-24 — Bounded corrective planner retry and failed-probe evidence (D-167)

`GatewayPlanner` now retries one successful gateway response that fails typed
plan decode/validation with a bounded correction turn containing the exact
validation error, declared step kinds and rejected JSON (bounded). Gateway and
transport errors are not retried. Evidence records `planner_attempts` and
`validation_errors` and aggregates provider calls, tokens, cost, credits and
latency across attempts; failed `agent-session plan` requests return the
partial probe/evidence with the existing error shape; live model-switching
trial evidence propagates attempts/errors. Empty optional `wait` placeholders
(empty object/array/string or a structural placeholder object) are
canonicalized to an omitted settle value; non-empty strings and other steps
remain strict.

Evidence: full API and CLI suites pass; flow tests cover retry success with
aggregated usage, two-attempt failure evidence, no retry on gateway errors and
wait placeholder normalization; handler tests cover failed probe evidence;
benchmark tests cover model-switching evidence propagation. Live on the
restarted API with `host-desktop` session
`2b135ea8-0975-4838-bcac-25b665040575`: `Type hello into the focused field`
failed first validation (`agent key requires a value and no action`), retried
and returned a validated `wait` plan (attempts 2, 2 calls, 1,001/36 tokens,
988 ms, cost 0), with goal/revision/action history unchanged; four other
goals passed in one attempt. CLI `agent-session plan` exposed the same
attempts=2 evidence. Live model-switching experiment
`6f0ad76e-8d71-47b1-922c-2be968e1999e` passed 1/1 on `host-desktop` (6 actions,
638 ms, metric 431.135 ms, planner/context verified, local-first,
ollama/qwen3.5:4b). Remaining gaps: small local models still make weak semantic
choices or conservative waits for some goals (retry fixes contract errors, not
reasoning quality); concrete provider/model swaps remain AI Gateway-owned;
remote step-hook batching needs `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` and a
trusted node with `device-control:read`; upstream external benchmark adapters
require operator installation. Owner: Device Control runtime and AI Gateway
teams.

### 2026-12-24 — Managed-browser perception graph qualification and typing timing (D-166)

Managed-browser frame perception graphs and optimization spaces are now live
qualified, and typing-test WPM is measured from fixture start instead of
clamping elapsed time at the first input event. The old single-action
whole-text runs reported 10,762–12,468 WPM because the timer started and ended
in the same input event; the corrected measurement includes observation and
dispatch latency and keeps text, per-key and OCR modes comparable. The graph
runner also uses one shared fixture summary string for Gate/Execute errors.

Evidence: full API suite passes; fixture regression test covers timer
initialization and no first-input reset. Live reaction-time frame graph
`e98d06b7-7421-41cb-a9a1-8343de83b043` passed 1/1 (30 ms, 395 zero-error ticks,
4 nodes, 0 inference). Live typing OCR graph
`41af81e8-6e19-4c67-9240-cd92c5fcc9bd` passed 1/1 (2260.95 WPM, 224 ms, 1 tick,
0 errors). Live two-worker typing modes experiment
`6388adee-1c8f-4ac5-a020-efaa40809eb1` ran text 5454.55 WPM (2 actions, 111 ms)
and keys 3715.17 WPM (51 actions, 150 ms) concurrently. Live
`reaction-graph-topology` optimization ran 4/4 candidates over 2 workers
(medians 26.4–70.4 ms, all target_met) with no leftover ephemeral targets.
Remaining gaps: remote step-hook batching needs configured
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` and a trusted node with
`device-control:read`; upstream external adapters require operator installation;
concrete provider/model swaps remain AI Gateway-owned. Owner: Device Control
runtime/benchmark team.

### 2026-12-24 — Managed browser benchmark isolation and live graph trial (D-165)

Managed browser targets were reachable through the local Web Console workspace
proxy, so the previously unqualified live graph-browser benchmark path is now
evidence-backed. Opening the default target and running a live graph-browser
2048 heuristic experiment exposed a real production defect: every worker in
`ManagedBrowserFactory` reused the fixed `benchmarks-playground` request ID, so
parallel workers claimed the same target and one failed with `browser target
already has a driver`. `ManagedBrowserFactory` now creates a unique isolated
target per Open, retires it on claim/size failure, and `Release`s then removes
it on close via new internal `browsertargets.Service.Remove` (which refuses
claimed targets and deletes the profile/history).

Evidence: full API suite passes; new tests cover parallel distinct-target opens,
close retirement, failure cleanup and Remove safety. Live single-worker graph
trial `dcd01246-e97b-40fc-95a0-87c9f0c0a857` passed 1/1 on a managed target
(80 actions, 128 tile, 730 ms, 109.6 actions/s, graph nodes state/project/fast/
verify/execute each 80 executions/0 errors). Live two-arm two-worker experiment
`7fa168a0-c5ba-4464-9f34-7b1dfe82f4ab` ran both arms concurrently (30 actions
each, 32 tile, ~331–335 ms, ~90 actions/s) with no claim collision and no
ephemeral targets left behind. Remaining gaps: remote step-hook batching still
needs a configured reachable `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` and a
trusted node granted `device-control:read`; upstream external adapters require
operator installation; concrete provider/model swaps remain AI Gateway-owned.
Owner: Device Control runtime/benchmark team.

### 2026-12-24 — Canonical planner world-prompt ordering (D-164)

Default session-goal planner probes were failing validation with qwen3.5:4b
(`key` with an `action` field) even though the same world with alphabetically
sorted keys produced valid plans. `GatewayPlanner` now canonicalizes the
`AgentWorld` JSON before putting it in the prompt (sorted keys at every level,
numeric precision preserved with `json.Decoder.UseNumber`), making planner
prompts deterministic and stable across struct serialization changes.

Evidence: flow test asserts canonical key order and round-trip decoding; full
API and CLI suites pass. Live desktop session `39051ff3-f9a5-4be2-898d-339e6a7ac67e`
now returns validated plans for default, "Go back to the previous screen", and
"Report whether the current screen already shows the Settings application"
goals (local-only, ollama/qwen3.5:4b, 1 provider call, privacy confidential,
cost 0). Live Moto G7 session `861ca0b4-f403-4243-a153-2964ede3f6e1` probes the
default goal at local-only then local-first with state and semantics observed,
15 declared step kinds, validated `goal_met`, 1199 input/7 output tokens, cost
0. Live model-switching experiment `5de3faae-1edc-4b5e-a1ad-678f8a9c0aef`
passed 1/1 trial (6 actions, 471.97ms, `planner_verified=true`,
`planner_context_verified=true`, local-only→local-first). Remaining gaps: small
local models can still produce malformed plans for some prompts; concrete
provider/model swaps remain gateway-owned; remote step-hook batching still
requires a configured reachable control-plane base URL; upstream external
benchmark adapters require operator installation. Owner: Device Control
runtime/benchmark and AI Gateway teams.

### 2026-12-24 — Live session-world planner probe (D-163)

`agent-session plan` and the live model-switching planner probe now plan
against the real session world instead of a static goal-complete stub: the
session goal, live state, semantics when declared, executable step kinds,
pending steering and TV D-pad context, with coordinate `tap` excluded when no
frame is attached and `semantic-target` requiring semantics or a frame. The
endpoint accepts an optional `{"goal"}` body and CLI `agent-session plan <id>
--goal <text>` for deterministic planning checks. The probe returns goal,
step kinds, state/semantics observation facts, steering count, context error,
validated plan and gateway profile/provider/model/privacy/usage/cost evidence
without acting or changing revision/history. Live model-switching now requires
`planner_context_verified` in addition to gateway evidence and records the
context facts.

Evidence: control tests assert live world construction, goal override,
non-actuation and observation counts; handler tests cover body validation;
benchmark tests cover context evidence; CLI tests cover `--goal`. Full API and
CLI suites pass. Live session `f5e95d69-d60e-4741-b088-489bf5405bef` (desktop
goal "Open the Settings application and enable dark mode") probed `--goal
"Wait for the screen to settle"`: state observed, step kinds `[wait, key]`,
validated `wait` plan, profiles local-only then local-first, provider ollama,
model qwen3.5:4b, 1 provider call, privacy confidential, cost 0. Live
model-switching desktop experiment `d04b0171-d82e-480c-a855-404e6705190c`
passed 1/1 (6 actions, 461.43ms, context verified, state observed, semantics
unavailable, steering 1, 2 fallbacks); Moto G7 experiment
`88fda81e-01af-49aa-b364-611a40f68bb2` passed 1/1 (6 actions, 7535.74ms, 0
fallbacks, observations semantics 2/state 4, state+semantics observed,
plan goal_met, session `978b3944-14a2-49a5-9bd3-fcc39815004f`). Free-form
task-goal probes with qwen3.5:4b returned malformed plans (`key` with action,
`tap` without point) and failed validation honestly. Remaining gaps:
free-form session-goal planning quality depends on gateway model schema
adherence; concrete provider/model swaps remain gateway-owned; remote
step-hook batching needs a reachable configured control-plane base URL;
upstream external benchmark adapters require operator installation. Owner:
Device Control runtime/benchmark and AI Gateway teams.

### 2026-12-24 — Live gateway planner probe in sessions and model-switching (D-162)

The live `model-switching` harness now performs one real gateway planner
inference call under the switched runtime profile and requires gateway
evidence: matching profile, gateway call attempted with provider calls,
non-empty provider/model, and confidential privacy class/provenance. Sessions
expose the same bounded non-actuating probe through
`POST /api/v1/agent-sessions/{id}/plan` and
`device-control agent-session plan <id>`, which returns the validated plan plus
provider/model/usage/cost evidence without mutating revision or action history.
The live model-switching harness also uses the declared observation fallback
when a preferred channel is unavailable on the device, recording the fallback
in evidence; strict `disable_fallback` still fails.

Evidence: API tests cover the probe, runtime profile forwarding, non-actuating
behavior and profile-mismatch rejection; benchmark tests cover planner
evidence and observation fallback; CLI tests cover the new command; full API
and CLI suites pass. Live session `4a83e05a-c9dc-480c-a6a9-8405d9379e4b`
probed `local-only` then `local-first`: both returned role
`device-control.plan`, provider `ollama`, model `qwen3.5:4b`, 1 provider call,
`PRIVACY_CLASS_CONFIDENTIAL`, cost 0, validated `goal_met` plan (1.29s then
370ms). Live `model-switching` experiment
`e5db2be9-88e2-47b3-9f86-c5352e6fe07b` passed 1/1 trial with 6 actions,
metric 419.64ms, session `96b41653-4f37-46a6-a8fe-6b68449bc828`,
local-only→local-first, `planner_verified=true`, 425 input/7 output tokens,
cost 0, and 2 semantics→state observation fallbacks. Remaining gaps: the probe
validates gateway inference plumbing (non-actuating goal-complete plan), not
task planning quality; concrete provider/model swaps still depend on eligible
gateway candidates, credentials and consent. Remote step-hook batching still
needs a reachable configured control-plane base URL; upstream external
benchmark adapters require operator installation. Owner: Device Control
runtime/benchmark and AI Gateway teams.

### 2026-12-24 — Gateway inference-profile switching (D-161)

Runtime switching now carries a caller-owned gateway locality/cost stance:
`local-only` (default), `local-first`, `cheap-first` or `quality-first`. It is
validated in route capture, carried per run through `AgentRuntimeOptions` into
the generated gateway `RunRequest.Profile` (and recorded in planner inference
evidence), persisted/switched on agent sessions, supplied as a delegated-run
default or explicit field, mapped from benchmark controller options, and
surfaced in CLI and Studio runtime controls. AI Gateway continues to own
provider/model resolution, privacy, consent and spend policy. The live
`model-switching` architecture harness now switches profile with the runtime
variant and requires `profile_switched` evidence.

Evidence: flows tests assert all profile enum mappings and evidence; route/
control/benchmark tests cover validation, route mapping, session switch/run
defaults and model-switching evidence; full API and CLI suites, UI 64 files/465
tests, lint, strings, `tsc --noEmit`, production build and CLI primitive
evidence pass. Live restarted API exposes the agent-session option; session
`809a31ff-236a-4330-a089-b829b7fab747` switched to
`alternate/local-first/image-first/direct`, retained goal and recorded
`runtime_switched`, then cancelled; session
`1867b5b6-1ae9-43af-a781-de2646583533` rejected `remote-only` with HTTP 400;
served Studio bundle contains the profile controls. Remaining gaps: the
model-switching trial does not yet execute a live planner call under the
switched profile (forwarding is covered by planner tests); a concrete provider
or model swap still depends on gateway candidates, credentials and consent.
Remote step-hook batching still needs a reachable configured control-plane base
URL; upstream external benchmark adapters require operator installation. Owner:
Device Control runtime/benchmark and AI Gateway teams.

### 2026-12-24 — Recursive structured graph fields (D-160)

Graph component field metadata now supports recursive `object`, `array` and
`map` types with `fields`/`item` schemas and recursive validation. Color
predicates, detector regions/offsets, ROI/click/focus numeric arrays,
transformer field lists, router rules, declarative conditions and live
`bridge.plan.key_map` are now structured in Studio rather than raw JSON; the
editor renders nested object grids, array item add/remove with typed defaults,
and map key/value rows, preserving unknown keys and the whole-graph Advanced
JSON fallback. Free-form plan/default payloads remain JSON.

Evidence: every built-in benchmark/live graph component passes recursive
`ValidateFieldInfo`; UI tests edit nested predicate thresholds, add a region
with center coordinates and min_matches, and edit a live key_map; full API/CLI
suites and UI 64 files/465 tests, lint, strings, `tsc --noEmit` and build pass.
Live restarted API serves the recursive schemas (`detector.color.regions`
array<object>, `predicate` 12 nested integers, `router.rule.rules` array<object>,
live `bridge.plan.key_map` map<string>, `policy.rules.rules` array<object>) and
the served Studio bundle contains the new editor controls. Only Moto G7 was
reachable (degraded) and no managed browser target was available for a live
graph-browser trial. Remaining gaps: free-form plan payloads/operator JSON stay
JSON; remote step-hook batching needs a reachable configured control-plane base
URL; live model-switching measures session runtime configuration rather than a
remote LLM provider swap; upstream external adapters require operator
installation. Owner: Device Control runtime/benchmark and deployment teams.

### 2026-12-24 — Schema-generated nested agent-graph editor (D-159)

Graph component vocabularies now carry config-field metadata
(`framegraph.FieldInfo`: string/integer/number/boolean/enum/json, optional
values/default/multiline). Benchmark `graph_components` and live
`live_graph_components` expose `fields`; controller `graph` options declare
`format: graph|live-graph`. Studio `/benchmarks` renders those options as a
structured topology editor (output node, ordered node cards with id/type/inputs,
schema-generated config fields, add/remove nodes) and keeps whole-graph JSON
under Advanced JSON; unknown node keys are preserved.

Evidence: framegraph/benchmark/control tests assert coherent field metadata and
formats; UI test composes and submits a graph-browser topology through nested
controls; full API/CLI suites and UI 64 files/463 tests, changed-file lint,
strings, `tsc --noEmit` and build pass. Live restarted API serves 20 benchmark
components (16 with fields) and 22 live components (17 with fields), with
`graph-browser` graph format `graph` and `agent-session` graph format
`live-graph`; served Studio bundle contains nested editor labels. Connected
device targets were unreachable during the verification window, so no live
graph trial was run. Remaining gaps: `json` fields such as detector regions,
predicates, router rules and live policy rules still use JSON textareas rather
than recursive structured editors; remote step-hook batching still needs a
reachable configured control-plane base URL; live model-switching measures the
session runtime configuration rather than a remote LLM provider swap; upstream
external benchmark adapters still require operator installation. Owner: Device
Control runtime/benchmark and deployment teams.

### 2026-12-24 — Declared optimization spaces and Studio search runner (D-158)

The benchmark catalog now declares six `optimization_spaces` pairing benchmark
targets with bounded `SearchSpace` documents, including nested graph-path and
structural graph-variant search. `GET /api/v1/benchmarks` exposes them; CLI
`benchmark optimize --preset <id>` resolves a declared preset (with optional
`--benchmark` override) and Studio `/benchmarks` provides an Optimization search
section with preset summary, advanced editable space JSON, shared policy/
workers/seed/context and the existing live SSE/comparison watch. All paths use
the same validated `POST /api/v1/benchmarks/optimize` expansion and early-stop
engine; the experiment persists the optimization summary.

Evidence: catalog/handler/CLI/UI tests pass; full API/CLI suites and UI 64
files/462 tests, changed-file lint, strings/parity, `tsc --noEmit` and build
pass. Live restarted API serves six spaces (`reaction-observation-grid`,
`reaction-graph-topology` with one path dimension and two variants,
`typing-input-modes`, `2048-simulated-depth`, `minesweeper-simulated-depth`,
`delegation-efficiency-levels`). CLI preset `2048-simulated-depth` created
experiment `cbb1869d-0335-4af1-8155-9228e07340ac`, which completed all three
arms validly at metrics 128/128/256 with winner `simulated-policy-003`; served
Studio bundle contains the optimization controls. Remaining gaps: remote
step-hook batching still needs a reachable configured control-plane base URL;
live model-switching measures the session runtime configuration rather than a
remote LLM provider swap; upstream external benchmark adapters still require
operator installation. Studio's optimization space editor is JSON for nested
graph nodes, not per-node form widgets. Owner: Device Control
runtime/benchmark and deployment teams.

### 2026-12-24 — Revision-guarded runtime switching and Studio controls (D-157)

`SwitchAgentSessionRuntime` now enforces `expected_revision` before mutation,
matching action batches, skills and runs: missing revisions fail 400 and stale
revisions fail 409 without changing state or events. CLI runtime switches read
and send the current revision unless overridden. Studio `/sessions` shows the
current runtime, edits variant/observation preference/planning mode, switches
at the session revision, refreshes the skill projection and event timeline, and
renders the latest 50 session events with expandable detail JSON.

Evidence: control/handler/CLI/UI tests cover missing/stale/successful switches,
retained state, runtime event display and revision submission; full API, CLI
and UI 64 files/461 tests, lint, strings, `tsc --noEmit`, build and live
verification pass. Live session `7f2bbd39-1778-4755-bcc6-c9544bc1ce7e`
rejected missing revision 400 and stale revision 409, accepted CLI switch to
`alternate / image-first / direct`, retained goal/context and recorded
`runtime_switched`; served Studio bundle contains runtime controls. Remaining
gaps: remote step-hook batching still needs a configured reachable control-plane
base URL; live model-switching measures the session runtime configuration rather
than a remote LLM provider swap; upstream external benchmark adapters still
require operator installation. Owner: Device Control runtime/benchmark and
deployment teams.

### 2026-12-24 — Studio live observation stream (D-156)

Studio `/sessions` now exposes the session's switchable live observation stream
with Follow/Stop live, status, start errors and the latest events (selection,
snapshot/change, gap, health, guidance). Selection changes from Observe switch
the server source on the same connection and render as a new selection event.
Leaving the session, cancelling or unmounting aborts the stream and clears
state.

Evidence: SessionsPage SSE test streams selection → state snapshot → selection
change → logs snapshot on one connection and checks rendering; full UI suite 64
files/460 tests, strings/parity, changed-file lint, `tsc --noEmit`, production
build and live restarted bundle checks pass; live follow on host-desktop session
`4d1768e8-792a-43e8-8df2-9c60aedc6eaa` emitted selection then a state snapshot on
one connection. Remaining gaps: remote step-hook batching still needs a
configured reachable control-plane base URL; live
model-switching measures the session runtime variant rather than a remote LLM
provider swap; upstream external benchmark adapters still require operator
installation. Owner: Device Control runtime/benchmark and deployment teams.

### 2026-12-24 — Studio session skill catalog surface (D-155)

Studio `/sessions` now renders the session-scoped declared skill catalog with
applicability, exact gaps, tags, step templates, and schema-generated controls
for string, integer, boolean and enum parameters. Applicable skills run through
the normal session flow owner with typed arguments and the current revision;
inapplicable skills expose no run action. The UI queries the projection again
after session updates and shows returned outcomes.

Evidence: SessionsPage tests cover the summary, inapplicable gaps/no action,
schema-generated inputs, typed requests for integer/enum/boolean parameters at
the current revision, and outcomes. Full UI suite 64 files/459 tests, locale
parity, strings check, changed-file lint, `tsc --noEmit`, production build and
live restarted bundle/API checks pass. Remaining gaps: remote step-hook
batching still needs a reachable configured control-plane base URL; live
model-switching measures the session runtime variant rather than a remote LLM
provider swap; upstream external benchmark adapters still require operator
installation. Owner: Device Control runtime/benchmark and deployment teams.

### 2026-12-24 — Remote-hosted session batch step hook (D-154)

Remote-hosted interactive-session batches can now run as one Bridge `flow run`
dispatch with a token-authenticated step-boundary hook when
`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` points at a control-plane URL
reachable by trusted nodes. Before each step the node calls the control plane;
pause, takeover, cancellation or new steering halts before the next device
effect, and the returned chapters project to the same per-action outcomes and
events as local batches. The hook fails closed on unreachable/invalid
responses, expires with the batch, and falls back to bounded per-action
dispatch when no safe reachable base URL is configured.

Evidence: node flow hook continuation/halt/error tests, remote batch success
under one dispatch, remote steering mid-batch halt + event/token-expiry test
(`-race`), per-action fallback test, hook-module and node flow-handler tests,
CLI binding tests. Remaining setup gap: actual cross-host deployment must
configure and expose the hook base URL; without it remote batches remain
bounded per action. Live model-switching measures the session runtime variant
rather than a remote LLM provider swap; upstream external benchmark adapters
still require operator installation (Studio skill rendering delivered in D-155).
Owner: Device Control runtime/benchmark and deployment teams.

### 2026-12-24 — Declared coordinate-free device-skill catalog (D-153)

Declared `device-control.skills.catalog/v1` now provides nine queryable,
typed, coordinate-free skills (`settle`, `launch-app`, `focus-app`,
`open-settings`, `select-control`, `type-into-control`, `send-key`,
`assert-foreground`, `assert-control-text`) with operator overlay, session
device applicability projection and exact gaps, revision-guarded execution, and
API/CLI surfaces. Live verification: browser-target session
`990b2f98-cdc1-4815-b34d-315aaf0b6f26` projected all nine skills with honest
gaps (for example `launch-app: app-lifecycle`), ran `settle` 4/4 under one run
`bb779108-e78b-4211-a943-9539c004c0c8`, and live experiment
`be88b2b7-ec08-44c6-9195-240379ff1a71` passed semantic/skill/agent arms 4/4
with the skill arm executing catalog `settle` (`count=4`, `settle_ms=1`,
`skill-flow`, run `b84ac9b6-8b14-4ff3-8fad-b171fb49b7f3`).

Remaining gaps at D-153 (remote batch hook delivered in D-154): live
model-switching measures the session runtime variant rather than a remote LLM
provider swap; upstream external benchmark adapters still require operator
installation (Studio skill rendering delivered in D-155). Owner: Device
Control runtime/benchmark team.

### 2026-12-24 — Live skill and agent delegation (D-152)

`delegation-efficiency` now supports all four live levels on a real Device
Control agent session. Live experiment
`1e67cb8b-a521-4bcd-931c-1ad73af71d58` on managed browser target
`browser:c0a98d16-8b59-52bb-a83b-59acc20dcb83` passed all arms with 4 actions:
direct 4 parent round trips (400 modeled tokens), semantic 1 round trip (100),
skill 1 round trip via `skill-flow` (100, run present, `skill_executed` event
recorded), and agent 1 round trip via `agent-run` (100, completed/passed,
`goal_verified=true`, 4/4 actions, 5 planner calls, 0 inference calls). The
agent level runs the real bounded agent loop on a wait graph with independent
screen-state verification; the skill level runs a named coordinate-free
workflow through the session flow owner. Evidence is labelled
`delegated_framework`, `delegated_run_id` and per-level counts.

Remaining gaps at D-152 (skill catalog delivered in D-153 and remote batch
hook in D-154): live model-switching measures the session runtime variant
rather than a remote LLM provider swap; upstream external benchmark adapters
still require operator installation. Owner: Device Control runtime/benchmark
team.

### 2026-12-24 — All-surface live session throughput qualification (D-151)

Live experiment `3274c522-7f02-4f7e-b84e-d3e095edb04f` passed all four
`session-action-throughput` arms with 32/32 actions: browser key 322.67
actions/s (99 ms batch), browser semantic-target 28.52 actions/s (1,122 ms
batch, 35.3 ms incremental), Android key 12.67 actions/s (2,524 ms batch,
2,177 ms fixed setup, 11.2 ms incremental), and local desktop key 12.50
actions/s (2,559 ms batch, 82.3 ms incremental). Every measured surface now
clears 10 actions/s in the declared 32-action batch. Desktop became measurable
after preserving local-operator authority in async experiments and restoring
the exact helper-issued lease token; browser targets improved after one
control claim per session batch; idle desktop observation latency is bounded by
a 50 ms PipeWire keepalive (20 fps preview ceiling).

Generic flows on `host-desktop` now reuse the local desktop helper claim's
owner lease (`executeWithBinding` acquires through
`desktopLocalStrategy.AgentLease` and releases the claim at flow end); live
post-restart agent-session screenshot observation returned available 1280x720
evidence in 1,734 ms with 640x480 Xvfb regression coverage. Remaining gaps at D-151 (remote batch hook delivered in D-154):
external upstream benchmark adapters still require operator installation (or a
configured reachable hook base URL for the remote batch lane). Owner: Device Control
runtime/benchmark team.

### 2026-12-24 — Declared live session throughput benchmark (D-150)

`session-action-throughput` now measures real coordinate-free session action
throughput (actions/s) through the benchmark catalog, CLI and experiment store,
including browser targets resolved under the experiment owner. Live Moto G7 and
managed-browser experiment `63bf1ae5-510f-479e-a0fc-6d35728dfe0a` passed 32/32
actions in every arm: browser key 11.63 aps, browser semantic-target 8.74 aps,
Android key 12.08 aps (fixed Android setup 2,345 ms; incremental 9.8 ms per
key). Warmup is reported separately so cold fixed setup, bridge warmup and
measured batch latency are not conflated.

Evidence: throughput benchmark/fake-backend tests, catalog/handler counts
updated to 39 total / 31 available / 8 architecture, CLI suite and primitive
evidence pass. An earlier pre-warmup experiment
`8b1e0524-affb-44c8-9f33-b569663832cf` measured browser key 31.66 aps and
semantic 14.61 aps, showing host-load sensitivity.

Resolved in D-151 (desktop and semantic-target gaps): desktop `session-action-throughput` was blocked at
the architecture Gate because asynchronous experiment context loses
`operator.Local(ctx)` and the signed local desktop helper is rejected for the
caller; separately, local desktop agent-session batches cannot yet keep their
viewer claim across sequential batches (releasing it stops the helper stream and
re-open returns `device screen is unavailable`). A prior attempt to mint a new
desktop-owner bearer and release the lease after each batch broke local desktop
graph qualification and was reverted. Clearing the desktop path needs the
desktop runtime owner to preserve local-operator authority for the experiment
or keep the session's viewer claim alive across batches without allowing
concurrent session claims. Semantic-target throughput is load-sensitive
(8.7–14.6 aps) and remains the closest surface to the 10 actions/s floor.

### 2026-12-24 — Live provider faults and runtime variant switch (D-149)

All seven architecture-resilience scenarios now run against real Device Control
agent sessions with `transport=live-session` and `device=<id>`. Session-scoped
provider faults (`SetAgentSessionFault`) block the preferred observation
provider for capability loss or serve authentic earlier provider observations
for observation lag; `SwitchAgentSessionRuntime` switches the live runtime
variant (observation preference and planning mode) while retaining goal,
context, steering, action history and revision. The API exposes
`POST /api/v1/agent-sessions/{id}/runtime` and the CLI adds
`agent-session runtime` plus benchmark transport/device/batch/settle/inject
flags.

Evidence: control tests cover provider blocking, lag timestamps and runtime
switch retention/run defaults; fake-backend harness tests cover the three new
scenarios and negative controls. Live Moto G7 (`android-6affcac615a281a2`)
experiment `57524edc-0cdb-4c74-9dae-3ca088a77ccc` passed all seven scenarios;
live negative controls `b91e7ef2-4849-42d7-8340-048c99554f51` (disabled
fallback: 2 skipped, no recovery) and
`0cddcf61-389f-4579-b304-cc3e6855720c` (ignore staleness: 2 stale observed, 0
detected, 2 stale actions) failed as expected.

Remaining gaps: live delegation `skill`/`agent` levels require a delegated-run
backend; live `model-switching` measures the session runtime variant switch
(observation preference/planning mode) rather than a remote LLM provider swap.
Owner: Device Control runtime/benchmark team.

### 2026-12-24 — Live-session architecture fault injection (D-148)

Architecture-resilience benchmarks can now run real fault injection against
Device Control agent sessions with `transport=live-session` and `device=<id>`.
Live steering injects `SteerAgentSession` after the first action starts and
measures batch-stop latency with no post-ack action starts and retained pending
steering; human interference injects `take_over`, verifies yield and releases
to active; shared hardware pressure runs baseline/pressure real batches under
CPU contention; delegation measures real direct vs semantic act calls and
counted parent round trips. Unsupported live scenarios (capability loss,
interface disagreement, model switching) fail closed with a clear reason.

Evidence: Go tests cover the live seam with a fake backend (steering, takeover,
pressure, direct/semantic delegation, gate fail-closed); live Moto G7
(`android-6affcac615a281a2`, session cleanup verified) experiment
`d9f73944-ca94-4433-97fa-8f3014abea35` passed all four live scenarios:
steering 19.811 ms (injected after first action, 0 unwanted, 1 pending steering),
takeover yield 1.773 ms (released active, 0 unwanted), pressure 8/8 baseline and
8/8 under load, delegation semantic 1 parent call / 8 device actions. A prior
same-Day run measured 27.284 ms steering / 10.318 ms takeover and 2,508 ms
baseline vs 2,347 ms pressure wall time. Agent-session cleanup cancels sessions after each trial.

Remaining gaps: real-provider fault injection for capability loss, interface
disagreement and model switching is still unavailable; live delegation skill/
agent levels require a delegated-run backend. Owner: Device Control
runtime/benchmark team.

### 2026-12-24 — Schema-generated controller option controls (D-147)

Controller options now carry declared type metadata (`string`, `integer`,
`number`, `boolean`, `enum`, `json`) plus optional `multiline`, and Studio
`/benchmarks` renders schema-generated enum selects, checkboxes, numeric/text
inputs and JSON editors instead of only seeded raw JSON. The raw JSON editor
remains available under Advanced JSON; invalid JSON option edits show a hint
and are not applied.

Evidence: catalog test validates every controller option's type coherence and
defaults; UI test seeds defaults then changes an enum, integer and boolean and
asserts the exact experiment request body; BenchmarksPage tests (9), strings
generation/parity, type-check, ESLint and production build pass.

Remaining gaps: the UI form covers flat declared options; nested/graph edits
still use the advanced JSON editor (or optimization spaces). Live fault
injection across real transports and upstream external adapters remain open.
Owner: Device Control benchmark/Studio team.

### 2026-12-24 — External adapter contract and setup probe (D-146)

External benchmark adapters now implement a versioned `describe`/`trial`
contract (`vrooli.device-control.benchmark-adapter/v1`) with task selection,
outcome/metric/task/token validation and a setup readiness probe that does not
consume trials. `POST /api/v1/benchmarks/{benchmark}/adapter-check` and CLI
`benchmark adapter-check` report adapter identity/version, readiness, task
inventory, capabilities and issues; a bundled `adapters/reference_adapter.py`
conformance fixture and README document the contract and can be used locally.

Evidence: Go tests cover describe readiness/issues/invalid/timeout and trial
schema/outcome/task/metric/token validation, reference adapter execution,
handler 200/400/403/404 paths, CLI manifest and primitive evidence. Live
restarted API and built CLI probed the reference adapter ready (tasks
`echo`/`echo-fail`) and not-ready (actionable issue, non-zero CLI exit).

Remaining gaps: upstream suites still require operators to install their
environments and implement an adapter; the describe probe only checks the
adapter process contract, not the upstream environment internals. Credential
injection is via controller env, not a dedicated secret store. Owner: Device
Control benchmark team.

### 2026-12-24 — Architecture-resilience harness (D-145)

All seven architecture-resilience benchmarks are now runnable on a deterministic
in-process harness built on the real `agentgraph` execution engine. Scenario
data (workload, steps, fault window, lag, channels, levels) lives in
`catalog.yaml`; `architecture-harness` controller options select the
architecture policy under test. Fault injection covers capability loss with
declared fallback, stale-channel disagreement, live steering, mid-run policy
switching with engine-state retention, real CPU contention, human takeover
yield and delegation levels. Negative controls fail closed (disabled fallback,
ignored staleness, cached steering, ignored takeover). Evidence is labelled
`surface=in-process`, `engine=agentgraph`; delegation token values are modeled
from counted parent round trips.

Evidence: unit tests cover every harness and negative control, validation and
experiment-suite execution; catalog stats are now available 30 / planned 0 /
requires_setup 8; CLI flags/manifest/primitive evidence and handlers updated.

Remaining gaps: these are architecture microbenchmarks on a synthetic
checklist workload, not live browser/device measurements; live fault injection
across real transports, schema-generated controller option forms and external
suite adapters remain open. Owner: Device Control benchmark team.

### 2026-12-24 — Portable checksummed experiment exports (D-144)

Experiment records now export as a versioned, self-contained JSON bundle with
the request/arms/environment, full event ledger, trace summaries, optional
bounded full traces, route decision/feedback lineage and a canonical SHA-256
checksum. `GET .../experiments/{id}/export?include_traces=1`, `benchmark export
<id> [--out <file>] [--include-traces]` and Studio's **Export record** link use
the same contract. Integrity tests reject mutated records; handler tests cover
404/403 and attachment headers; CLI guards pass.

Import (`POST /api/v1/benchmarks/experiments/import`, CLI `benchmark import
<file>`) validates schema/catalog version/checksum/identity and transactionally
restores the experiment, ledger, included full traces and compatible routing
lineage; existing experiment ids are refused and conflicting shared rows fail
closed while equivalent rows are skipped idempotently. Tests cover roundtrip,
overwrite refusal, tamper and identity rejection, export bounds and handler
error paths.

Remaining gaps: import requires the persistent SQLite store (no memory-only
restore) and cannot reconstruct traces from summaries when an export omitted
`include_traces`; architecture-harness/external-adapter gaps remain below.
Owner: Device Control benchmark team.

### 2026-12-24 — Benchmark replay, regression comparison and architecture declarations (D-142, D-143)

Completed or interrupted benchmark experiments now replay their persisted
event ledger over the existing SSE endpoint after an API restart (`after` /
`Last-Event-ID`); every published event checkpoints the ledger so interrupted
runs keep what actually happened, while legacy rows fall back to one honest
`experiment_state` event. `benchmark compare` / the experiment compare endpoint
reports per-arm metric, success, latency, throughput, cost and inference deltas
against an explicit baseline or the most recent older matching run, including
configuration drift and added/removed arms. The catalog now declares seven
`planned` architecture-resilience benchmarks and an `architecture-resilience`
suite; each entry names the harness it still needs.

Evidence: unit tests cover persisted event replay/after filtering, incremental
interruption checkpoints and legacy fallback, comparison classification/
tolerance/auto-baseline exclusion, handler SSE replay and compare 404/400
paths, catalog validation/overlay honesty and suite membership; CLI manifest,
primitive-evidence guards, Studio comparison rendering test, full UI suite and
type-check pass. Live restarted API replayed stored events after a second
restart and auto-selected the previous matching baseline for comparison with a
real improved verdict.

Remaining gaps: architecture-resilience benchmarks need real fault-injection and
instrumentation harnesses (capability removal, interface lag, live steering,
model swap, GPU/CPU contention, human takeover, delegation-level pairing);
controller options remain seeded JSON; external suites remain `requires_setup`
adapters. Owner: Device Control benchmark/Studio team.

### 2026-12-24 — Live benchmark sandbox and suites added (D-141)

The benchmark engine already had the twelve local fixtures, graph controllers,
early stopping, search and routing evidence. Studio now exposes a data-driven
sandbox that composes declared suites/benchmarks and controller arms, starts a
normal experiment with policy/budget/workers/seed/context, and watches the SSE
experiment event stream live.

Evidence: backend catalog validation/overlay tests for suites plus handler
catalog projection pass; UI BenchmarksPage tests (6) cover suite selection,
sandbox request composition, live SSE trial event display and existing flows;
eslint, i18n string generation/parity and the production UI build pass. Live
restarted API returned six suites and experiment
`5a7e4855-f045-46a2-9291-9f443c2e65b0` emitted the five expected SSE event types
with an honest `turn_budget`/`max_trials` stop; served UI bundle contains the
sandbox.

Remaining gaps: controller options are edited as seeded JSON rather than
schema-generated nested forms; external suites remain `requires_setup`
adapters; completed experiments only emit the synthetic state event on SSE, so
durable event replay for completed runs would need an explicit event-query
contract. Owner: Device Control benchmark/Studio team.

### 2026-12-24 — Session live observation and local batch flow qualified (D-139, D-140)

Interactive sessions now follow their selected live modalities on one stream and
replace the source when `observe`/`configure` changes the selection; `observe`
returns transport guidance for the chosen modalities, semantic controls expose
opaque refs and bounds, and locally hosted `act` batches run the valid prefix as
one flow with pause/steering/cancel still stopping at action boundaries.

Evidence: live Moto G7 (`android-6affcac615a281a2`, wireless ADB, screen off)
session `7f3c0ac5-4f3e-44e3-a70a-2985f3db7871` emitted `selection ["state"]`,
guidance, state snapshot; configuring `["state","logs"]` emitted a new selection
event, logs snapshot (138 ms) and state snapshot on the same SSE connection.
Batch session `27e6d273-95e2-472e-8880-a5334d8774fc` passed 32/32 `wait`
coordinate-free actions in 2,454.3 ms (one run id, 13.0 actions/s end-to-end)
against 2,048.4 ms for one action, measuring lease/preflight/orchestration
overhead rather than device input transport. `go test ./internal/control
./handlers/control -count=1` and the full CLI suite pass, including new stream,
handler, guidance/reference and single-run batch tests.

Remaining gap: remote-hosted agent-session batches still dispatch per action
because the node owns its local session and has no mid-batch step hook; a live
browser/managed-target semantic session follow was not re-qualified after this
change (unit coverage only), and 10+ actions/s still depends on the surface's
input transport (previously measured on the Android bridge, not all devices).
Owner: Device Control runtime/control team.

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
