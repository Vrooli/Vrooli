# Benchmarks and playground

Device Control exposes a declared benchmark catalog, a local browser playground
and an experiment runner that screens configurations with early stopping.
Benchmarks are declarations in `api/internal/benchmarks/catalog.yaml`, not
branches in a runner. An entry that is not runnable is still visible with
`status: planned` or `status: requires_setup` and the exact missing setup, so
gaps are queryable instead of implied.

The suite answers "which configuration actually works, and should we keep
spending trials on it?" without turning every experiment into a full sweep.

## Choose a combination

Use three tiers instead of one giant suite:

| Tier | Purpose | Entries |
| --- | --- | --- |
| Local playground (available now) | Cheap, deterministic, local checks of latency, localization, continuous control, planning, logic and throughput | `reaction-time`, `aim-trainer`, `whack-a-mole`, `typing-test`, `chrome-dino`, `flappy-bird`, `pong`, `rhythm`, `2048`, `snake`, `tetris`, `minesweeper` |
| External capability suites (`requires_setup` by default) | Credible claims across realistic apps and platforms; plug in upstream harnesses through the external-command adapter rather than reimplementing them | `screenspot`, `miniwob`, `browsergym`, `webarena`, `visualwebarena`, `androidworld`, `osworld`; `gymnasium` is an environment interface, not a benchmark on its own |
| Architecture resilience and live session throughput | Deterministic fault-injection and resource-pressure measurements on the real `agentgraph` engine, plus live-session provider faults, runtime switching and real session action throughput; evidence is labelled `surface=in-process` or `surface=live-session` | `dynamic-capability-loss`, `interface-disagreement`, `live-steering-latency`, `model-switching`, `shared-hardware-pressure`, `human-interference`, `delegation-efficiency`, `session-action-throughput` |

Run the local playground on every change. Run a small external suite only when
a capability claim needs it, and keep each target cohort separate. Do not
average browser, Android, desktop and physical-device cohorts into one score.

Every benchmark declares a `level`:

| Level | Meaning | Examples |
| --- | --- | --- |
| 0 | Infrastructure overhead | capture, serialization, input dispatch |
| 1 | Perception and grounding | `screenspot` |
| 2 | Reactive control and timing | `reaction-time`, `aim-trainer`, `whack-a-mole`, `chrome-dino`, `flappy-bird`, `rhythm` |
| 3 | Interaction and throughput | `typing-test`, `pong`, `miniwob`, `browsergym` |
| 4 | Workflow and planning | `2048`, `snake`, `tetris`, `minesweeper`, `webarena`, `androidworld`, `osworld` |
| 5 | Collaboration and steering | live corrections, interruption and delegation |

## Local playground fixtures

All twelve local fixtures share one fixed 800x600 stage, seeded PRNG, token-scoped
oracle and reset-on-reload contract:

| Benchmark | Task | Primary metric | Target | Scripted baseline |
| --- | --- | --- | --- | --- |
| `reaction-time` | Click the green target | `reaction_ms` (lower) | 450 | Frame loop or oracle observation |
| `aim-trainer` | Click ten targets | `targets_per_second` | 2.5 | Oracle coordinates through the browser input path |
| `whack-a-mole` | Hit briefly visible moles | `hits_per_second` | 1.5 | Frame detection or oracle observation |
| `typing-test` | Type the sentence | `wpm` | 40 | One text event or one event per key |
| `chrome-dino` | Jump seeded obstacles with Space | `score` | 500 | Timing policy over obstacle state |
| `flappy-bird` | Keep the bird in moving gaps | `obstacles_passed` | 5 | Gap-center flight policy |
| `pong` | Return ten serves with arrow keys | `return_percent` | 80 | Intercept prediction and paddle keys |
| `rhythm` | Press lane keys on the beat | `timing_error_ms` (lower) | 120 | Wait for due time, one key per note |
| `2048` | Combine tiles with arrow keys | `max_tile` | 128 | Bounded expectimax over the revealed grid |
| `snake` | Steer to food without colliding | `max_length` | 12 | BFS path to food with flood-fill safety fallback |
| `tetris` | Rotate, place and hard-drop pieces | `lines_cleared` | 3 | One-step placement heuristic |
| `minesweeper` | Deduce safe cells and flag mines | `completion_rate` | 1.0 | Constraint deduction with lowest-risk fallback |

The scripted controllers are **harness baselines**, not vision models or claims
about model decision quality. They read the fixture's declared oracle state and
exercise the real browser input path. Future controllers can use screenshots,
accessibility, CDP or device actions without changing the fixture or benchmark
declaration.

## Sandbox and suites

Studio `/benchmarks` includes a live **Benchmark sandbox**. It is built from the
same declarations the runner consumes: select one or more available benchmarks
(or a declared suite), compose one or more controller arms with schema-generated
option controls (enum selects, boolean checkboxes, numeric and text inputs, and
multiline JSON editors declared by `controllers[].options[].type`/`multiline`
with a **Default** choice; raw options JSON remains available under **Advanced
JSON** for undeclared options), set the early-stop policy, budget, workers, seed
and context, then start an experiment. Graph `json` options with a declared
`format` (`graph` or `live-graph`) render a nested editor built from
`graph_components[].fields`/`live_graph_components[].fields`: select the output
node, add/remove ordered node cards, set node id/type/inputs and edit each
component's declared config fields, with whole-graph **Advanced JSON** retained
as the escape hatch for guards and free-form values. Component field metadata
is recursive: objects render nested property groups, arrays render add/remove
item cards with typed defaults, and maps render add/rename/remove key-value
rows, so predicates, regions, points, rules, conditions and key maps are edited
structurally. The same panel includes **Optimization
search**: choose a declared `optimization_spaces` preset, inspect its base
controller, dimension/variant counts, sampler, candidate cap and target
benchmarks, optionally edit the selected space JSON, and launch it through
`POST /api/v1/benchmarks/optimize` with the same policy/workers/seed/context.
The sandbox opens
`GET /api/v1/benchmarks/experiments/{id}/events` over SSE and shows
`trial_started`, `trial_finished`, `arm_stopped` and `experiment_finished`
events live alongside the polling experiment snapshot; it never invents a
metric or stop reason that the API did not report.

Declared suites in `catalog.yaml` are data and can be overlaid by operators:

| Suite | What it is for | Benchmarks |
| --- | --- | --- |
| `smoke` | Cheap cross-section for regression checks | `reaction-time`, `typing-test`, `2048`, `minesweeper` |
| `reactive-control` | Perception-to-action and continuous feedback | `reaction-time`, `aim-trainer`, `whack-a-mole`, `chrome-dino`, `flappy-bird`, `pong`, `rhythm` |
| `planning-reasoning` | Spatial, rapid and logical planning | `snake`, `tetris`, `2048`, `minesweeper` |
| `interaction-throughput` | Text and pointer throughput | `typing-test`, `aim-trainer`, `whack-a-mole` |
| `all-playground` | Full local screen (twelve fixtures) | all twelve local fixtures |
| `device-smoke` | Connected-device workflow with independent verification | `android-open-settings` |
| `architecture-resilience` | Deterministic in-process agentgraph-harness suite (also runnable live-session) | `dynamic-capability-loss`, `interface-disagreement`, `live-steering-latency`, `model-switching`, `shared-hardware-pressure`, `human-interference`, `delegation-efficiency` |
| `live-session-throughput` | Real coordinate-free session action throughput on a live device, browser target or desktop | `session-action-throughput` |
| `planner-quality` | Live gateway planner decisions against declared goal cases on a connected device | `planner-decision-quality` |
| `rich-browser-planner-quality` | Isolated managed-browser rich semantic fixture planner decisions (workspace selection, editable focus, semantic targets, keys, waits, completion) | `rich-browser-planner-quality` |

Start a new controller or model with `smoke` and `reactive-control` to reject
clearly bad configurations under a small trial budget, then run the relevant
specialist suite and only then an external suite for the capability claim.
Use `workers` and `max_total_trials`/`max_wall_ms`/target early-stop controls to
stop spending trials as soon as an arm is good enough or clearly below target.
External suites (`OSWorld`, `WebArena`, `VisualWebArena`, `ScreenSpot`,
`BrowserGym`, `MiniWoB++`, `AndroidWorld`, `Gymnasium`) remain separate
`requires_setup` cohorts with their own adapters; never average them with the
local playground or physical-device cohorts.

## Architecture-resilience harness

The seven architecture-resilience benchmarks plus `session-action-throughput`
and `planner-decision-quality` run through the `architecture-harness`
controller. The seven resilience scenarios use a deterministic in-process
harness built on the real `agentgraph` execution engine (the same observer →
select → policy → executor tick engine used by declarative browser and live
agent graphs); all nine also have live-session execution
(`session-action-throughput` and `planner-decision-quality` are live-session
only). Each
catalog entry declares its scenario data (`architecture.harness`, `workload`,
`steps`, `fault_at_step`, `fault_duration_steps`, `lag_steps`, `channels`,
`levels`); the runner owns one generic loop and injects the declared fault at
the declared tick boundary. Controller options select the architecture policy
under test:

| Benchmark | Fault / measurement | Controller knobs | Metric |
| --- | --- | --- | --- |
| `dynamic-capability-loss` | Preferred observation channel becomes unavailable; declared fallback must recover | `observation_preference`, `disable_fallback` | `recovery_success_rate` |
| `interface-disagreement` | Secondary channel lags by `lag_steps`; policy compares channel sequences | `staleness_policy` (`check`/`ignore`), `observation_preference` | `stale_detection_rate` |
| `live-steering-latency` | Objective is replaced at a tick; behavior change and unwanted old-goal actions are measured | `steering_policy` (`live`/`cached`) | `steering_latency_ms` |
| `model-switching` | Policy variant swaps mid-run while engine-owned node state must survive | `model-switching` | `transition_overhead_ms` |
| `shared-hardware-pressure` | Real background CPU contention runs during the workload | `pressure_workers`, `cadence` | `success_rate` |
| `human-interference` | A human takeover window holds control; executor must withhold agent input and resume | `takeover_policy` (`yield`/`ignore`) | `yield_latency_ms` |
| `delegation-efficiency` | One workload runs at a declared delegation level | `delegation` (`direct`/`semantic`/`skill`/`agent`), `tokens_per_round_trip` | `coding_agent_tokens` |
| `session-action-throughput` (live-session only) | A single wait setup probe, one warmup action and a measured batch of N coordinate-free session actions; reports actions/s, fixed overhead and incremental per-action time | `transport=live-session`, `device`, `action_kind` (`wait`/`key`/`text`/`semantic-target`), `action_target`, `action_settle_ms` | `actions_per_second` |
| `planner-decision-quality` (live-session only) | Declared goal cases are probed through the live gateway planner against the real session world; validated plans are scored on `goal_met`/`step_kind`/action/value semantics, separate from contract validity. The planner's structured schema enum/descriptions and examples are generated from the declared step kinds/operation routes | `transport=live-session`, `device`; case data under `architecture.cases` (9 built-in cases) | `plan_quality_rate` |
| `rich-browser-planner-quality` (live-session, fixture-backed) | Declaration `architecture.fixture=rich-browser` serves the embedded rich semantic settings fixture at `/benchmarks/playground/fixture/rich-browser`; the runner opens one isolated managed browser target, navigates the fixture, creates the live session against its `browser:<uuid>` device, probes 10 goal cases (including native `role=option` workspace selection and focusing an editable field before typing) and retires the target | `transport=live-session` (no `device` required); case data under `architecture.cases` | `plan_quality_rate` |

Trial evidence states `surface: in-process`, `engine: agentgraph`,
`deterministic: true` and the measured counters (ticks, recovery channel,
stale observed/detected, steering latency/unwanted actions, switch overhead and
engine-state retention, pressure workers/wall time, yield latency/withheld
actions, or delegation round trips/device actions). Delegation token values are
explicitly **modeled** from counted parent round trips
(`token_measurement: modeled_from_parent_round_trips`) rather than claimed LLM
usage. Negative controls are part of the contract: disabling fallback, ignoring
staleness, caching the old goal, ignoring human takeover and similar
misconfigurations fail their benchmark.

### Live-session fault injection

Controller option `transport=live-session` runs supported scenarios on **real
Device Control agent sessions** against a live device (set `device` to the
device id, serial or exact name; `architecture_harnesses[].live_session` reports
which scenarios support it):

| Scenario | Live injection and measurement |
| --- | --- |
| `dynamic-capability-loss` | A session-scoped provider fault refuses the preferred observation modality before the provider read for the declared window (`SetAgentSessionFault` capability-loss). The real fallback provider keeps serving the device; the checklist advances only with a usable observation and requires fallback recovery. `disable_fallback` is a live negative control. |
| `interface-disagreement` | A session-scoped observation-lag fault keeps reading the real provider but serves an authentic earlier observation from the lag window (per-item `observed_at` timestamps). The harness compares channel timestamps, counts stale observations and applies `staleness_policy` (`check` detects/avoids, `ignore` is a live negative control). |
| `live-steering-latency` | A real coordinate-free `wait` batch runs; once the first action has started, `SteerAgentSession` injects a correction. The harness measures time from request to batch stop, confirms no `action_started` after acknowledgement and verifies the steering note is retained for the next plan. |
| `model-switching` | A live session runtime variant switch (`SwitchAgentSessionRuntime`: observation preference, planning mode and gateway `inference_profile`, persisted and audited) is injected mid-task. After the switch the harness makes one real gateway planner call (`ProbeArchitecturePlanner`) against the live session world (state, semantics, declared step kinds and pending steering; `planner_context_verified`) and requires `planner_verified` evidence: matching profile, attempted gateway provider call, non-empty provider/model, confidential privacy class/provenance and live context observation. It measures switch overhead plus the first post-switch step and verifies goal, context, steering, action history, state, monotonic revision, `profile_switched` and `planner_verified` while steps continue under the new variant; planner trial evidence also records `planner_attempts` and `planner_validation_errors` when present. If the preferred observation channel is unavailable the declared fallback channel is used and reported (`observations`, `observation_fallbacks`, `observation_fallback_reason`); `disable_fallback` remains strict. The profile is a caller locality/cost stance forwarded to AI Gateway; concrete provider/model selection remains gateway-owned, so this is not a claim of a specific remote model swap. |
| `human-interference` | A real batch runs; `take_over` is injected after the first action starts. The harness measures stop latency, checks no agent action starts/passes after acknowledgement, calls `release` and verifies the session returns to `active`. |
| `shared-hardware-pressure` | Baseline and pressure `wait` batches run on the same real session while real CPU contention workers consume host capacity; both must complete and baseline/pressure wall times are reported. |
| `delegation-efficiency` | `direct` executes one real session `act` call per action; `semantic` executes one batched `act` call; `skill` runs the declared catalog `settle` skill (arguments `count`, `settle_ms`) through `RunCatalogAgentSessionSkill`, recording `skill_executed` with catalog/arguments; `agent` starts a bounded live-graph agent run (`StartAgentSessionRun`) that plans one wait per iteration and verifies the terminal screen state. Evidence adds `delegated_framework`, `delegated_run_id`, `skill`/`skill_arguments`, skill pass/fail counts or agent run state/goal_verified/action/planner/inference telemetry. Counted parent round trips/device actions and modeled tokens are reported. |
| `session-action-throughput` | Live-session only. A single coordinate-free `wait` action measures fixed session setup without touching the device; one warmup action of the configured kind primes transport/bridge state; one measured batch of `architecture.steps` (2–32) actions reports `actions_per_second`, `batch_wall_ms`, `setup_wall_ms`, `warmup_wall_ms`, `fixed_overhead_ms` and `incremental_ms_per_action`. Supports `wait`, `key`, `text` and `semantic-target`. |
| `planner-decision-quality` | Live-session only. Each declared `architecture.cases` goal is sent through `ProbeArchitecturePlannerGoal` against the live session world. Validated plans are scored on expected `goal_met` or `step_kind` plus optional accepted `action`/`value` sets; evidence reports `plan_quality_rate`, per-case plans/errors/mismatches, contract failures, semantic mismatches, gateway failures, attempts, calls, tokens, cost and latency. Contract failures after the planner retry count as zero-quality cases when the gateway was reachable; gateway/transport failures fail closed. The built-in benchmark declares 9 cases: Enter, Tab and Escape key contracts, 250 ms and 1.5 s (1500 ms) waits, untimed wait and two already-complete cases. The planner's JSON schema derives a `step_kind` enum plus field descriptions from the live world's declared steps in decision order (`goal_met`, `step_kind`, `action`, `value`) and includes bounded route-derived examples. Planner prompts carry a bounded structured `available_controls` projection (class, label, refs, clickable/editable/focused state) and a deterministic semantics summary instead of raw semantic element trees; full semantics remains in runtime state for resolution and evidence. |

Live controls: `device`, `batch_actions` (1–32), `action_settle_ms`,
`inject_delay_ms` (post-first-action delay before injection), plus the
in-process policy options (`observation_preference`, `disable_fallback`,
`staleness_policy`, `steering_policy`, `takeover_policy`, `delegation`,
`pressure_workers`, `tokens_per_round_trip`, `action_kind`, `action_target`).
`session-action-throughput` and `planner-decision-quality` require explicit
`transport=live-session` and `device`; session-throughput steps must be between
2 and 32 and non-wait kinds require `action_target`. Browser targets are addressed as `browser:<target-uuid>` and
resolve under the experiment owner; a browser-target batch holds one control
turn for the batch. The local desktop is addressed as `host-desktop` and
requires a local-operator experiment context; each batch reuses and releases
the signed helper claim. Injection waits for an action to
actually start so steering/takeover latency measures runtime responsiveness
rather than lease/preflight setup. Live evidence states `surface: live-session`,
`engine: control-agent-session`, `deterministic: false`, the real
`device_id`/`session_id`, action outcomes and injected timing. Provider faults
are session-scoped, audited as `fault_injected` events and never persisted
across an API restart.

## Declared optimization spaces

`catalog.yaml` also declares `optimization_spaces`: data pairing one bounded
`SearchSpace` with its benchmark targets. They are overlaid like suites and
served by `GET /api/v1/benchmarks`; Studio renders them as the Optimization
search section and CLI `benchmark optimize --preset <id>` resolves them through
the catalog (an explicit `--benchmark` overrides preset targets). The ordinary
`/api/v1/benchmarks/optimize` endpoint still validates the space and expands
candidates, so presets cannot bypass bounds, graph validation or early stopping.

| Preset | What it screens |
| --- | --- |
| `reaction-observation-grid` | frame vs oracle observation and polling intervals on `reaction-time` |
| `reaction-graph-topology` | direct vs tracked pixel graph variants with a nested detector threshold path on `reaction-time` |
| `flappy-control-topology` | deadband, bird-tracker prediction horizon and flap cooldown nested graph paths on `flappy-bird` (8 candidates) |
| `typing-input-modes` | whole-text vs per-key delivery on `typing-test` |
| `2048-simulated-depth` | heuristic-2048 move budgets offline on deterministic `2048` |
| `minesweeper-simulated-depth` | deduction-minesweeper move budgets offline on deterministic `minesweeper` |
| `delegation-efficiency-levels` | direct, semantic, skill and agent delegation on the in-process architecture harness |

## Event replay and regression comparison

Experiment events have monotonic sequence ids and are persisted with the
experiment row. `GET /api/v1/benchmarks/experiments/{id}/events?after=<seq>`
(or `Last-Event-ID`) replays the stored ledger for a completed or interrupted
experiment after an API restart; legacy rows without stored events fall back to
one honest `experiment_state` event. `benchmark watch <id> [--after <seq>]`
uses the same stream.

`GET /api/v1/benchmarks/experiments/{id}/compare?baseline=<id>&tolerance_percent=5`
(`device-control benchmark compare <id> [--baseline <id>] [--tolerance-percent
<percent>]`) compares a candidate experiment with an explicit baseline or,
when baseline is omitted, the most recent older experiment with the same
benchmark/controller/context signature. Each benchmark/controller arm reports
primary-metric, success-rate, wall-latency, actions/second, cost and inference
deltas, whether the controller configuration changed, added/removed arms, and a
`regressed`/`improved`/`mixed`/`unchanged`/`incomparable` verdict. The default
5% tolerance keeps timer noise from masquerading as a regression; pass `0` for
exact arithmetic. A suite gate can fail on a non-`improved`/`unchanged`
verdict instead of trusting a single aggregate score. When Studio watches a
completed experiment it renders the same comparison envelope (baseline id,
verdict, per-arm classification and primary-metric delta) under the event
timeline; the sandbox still closes the event stream on terminal events after
replaying the stored ledger.

## Portable experiment records

`GET /api/v1/benchmarks/experiments/{id}/export` (CLI `benchmark export <id>
[--out <file>] [--include-traces]`) returns a self-contained
`vrooli.device-control.benchmark-experiment-export/v1` record containing:

- the experiment request, arms, trials, context, environment and route capture;
- the full event ledger (live or checkpointed);
- trace summaries, plus full observation traces when `include_traces=1`
  (bounded to 50 traces / 8 MiB; `traces_truncated` reports the bound);
- the persisted route decision and related route feedback lineage when present;
- `checksum_sha256`, a canonical SHA-256 over the record with that field omitted.

`VerifyExperimentExportChecksum` (and the API tests) recompute the digest, so a
tampered or incomplete export is rejected. Studio `/benchmarks` exposes an
**Export record** link on every experiment row. The export is the portable
counterpart to the offline trace replay and deterministic simulation contracts,
so an experiment can be archived, diffed or handed to a replay harness without
the live process or its SQLite store.

`POST /api/v1/benchmarks/experiments/import` (CLI `benchmark import <file>`)
restores such a record into a fresh or compatible store after checking schema,
catalog version, checksum and experiment/trace identity. The import is
transactional when the database supports transactions, inserts the experiment,
event ledger, full traces (when included in the export) and compatible routing
decision/feedback lineage, and **never overwrites an existing experiment id**
(`409 experiment_exists`). Shared trace/decision/feedback ids with different
content fail with `409 export_conflict`; byte-equivalent shared rows are skipped
idempotently. Trace summaries alone cannot be restored as traces, so pass
`include_traces=1` when the archive must restore replayable observations.

## Catalog and playground

`GET /api/v1/benchmarks` returns `version`, `benchmarks`, `stats`, `controllers`,
`suites`, `graph_components`, `replay_detectors`, `replay_policies`, `simulators`,
`task_sets`, `route_policies`, `recommendations`, `playground_url` and the
early-stop policy vocabulary.
`recommendations` is the measured ranking per benchmark aggregated from stored
experiments: it groups arms by configuration (kind, version, options), keeps
failed trials in the denominator, reports median/p95/best metric, success rate,
actions/second and cost, and names the best measured winner that meets the
benchmark target when one exists. An unmeasured configuration is never
recommended. `device-control benchmark list [--family ...] [--status ...]` is
the CLI projection.
`DEVICE_CONTROL_BENCHMARK_CATALOG_FILE` overlays an operator file by replacing
matching ids and appending new ones; validation rejects duplicate ids, missing
available fixtures, invalid metric directions, available external entries
without `adapter_command`, or unavailable entries without an explicit setup
reason.

The public playground is served at `/benchmarks/playground` (and
`/benchmarks/playground/{game}`) from the synthetic fixture embedded in
`api/internal/benchmarks/playground.html` and is proxied through the Studio UI
origin for the `/benchmarks` page. The page allows same-origin framing
(`X-Frame-Options: SAMEORIGIN`, CSP `frame-ancestors 'self'`) only for this
embedded surface; other API routes keep `DENY`. It grants no device or browser
authority. A human can open it and play by hand. An automated trial adds:

```text
?token=<32 hex>&seed=<int>
```

The page publishes latest state to `POST /benchmarks/playground/api/{token}/state`
and one final outcome to `POST /benchmarks/playground/api/{token}/result`.
Tokens are generated by the runner, expire with the in-process oracle and are
deleted after the trial. The oracle result is authoritative; the controller does
not get to declare its own score.

The built-in `scripted-browser` controller drives Device Control's managed
browser target service. It reuses one dedicated `Benchmark playground` profile,
claims it exclusively (a human-held claim is refused, never stolen), renews the
claim while long trials run, navigates each trial, counts actions and
observations, and closes the claim when the experiment ends. Its options are
declared:

| Option | Values | Use |
| --- | --- | --- |
| `observation` | `frame` (default), `oracle` | `reaction-time` can poll a decoded screenshot for the green target or read the fixture's declared oracle state; whack-a-mole can also detect the mole from the frame. |
| `input_mode` | `text` (default), `keys` | `typing-test` can send one text event or one event per character. |
| `poll_ms` | 1-500 | bounded polling interval for oracle state. |
| `record_trace` | `false` (default), `true` | Record a bounded observation trace for offline replay: frames with oracle labels on `reaction-time`/`whack-a-mole`, or turn states and actions on every turn-based fixture (`2048`, `minesweeper`, `snake`, `chrome-dino`, `flappy-bird`, `pong`, `tetris`, `rhythm`; graph/model controllers only on `2048`/`minesweeper`). |

## External-command adapters

External entries declare `family: external`, `adapter: external-command`, an
upstream link and the setup required before they become available. Once an
operator configures an adapter, the benchmark overlay may set `status: available`
and `adapter_command: ["<executable>", ...]`; a controller spec can also supply
`command`, `args`, `working_dir` and `env`. Both go through the same gate,
budget and early-stop engine as playground entries.

The adapter contract is schema
`vrooli.device-control.benchmark-adapter/v1` and one process per request:

- Request (stdin): `schema`, `operation` (`trial` or `describe`),
  `experiment_id`, `benchmark_id`, optional `task_id`/`task_set` (from
  controller options; empty `task_id` lets the adapter choose deterministically
  from `seed`), the full benchmark declaration, controller spec, `trial`,
  `seed` and `timeout_ms`.
- Trial output (stdout): exactly one JSON object with `metric` (number or
  null), `success` (bool), and optionally `schema`, `outcome`
  (`passed`/`failed`/`error`/`invalid`), `task_id`, `metric_name`, `reason`,
  `details`, `actions`, `observation_calls`, `inference_calls`, `input_tokens`,
  `output_tokens` and `cost_micros`. `outcome` must agree with `success`; a
  reported `metric_name` must match the catalog metric, and a reported
  `task_id` must match a requested one. Legacy adapters may omit the new fields.
- Describe output (`operation: describe`) reports `adapter` name, optional
  `version`, `ready` (bool), bounded `tasks` (up to 2000), `capabilities`,
  actionable `issues` and `details` without consuming a trial. A not-ready
  adapter answers succeed with `ready: false` and issues; an unsupported
  describe operation fails closed.
- It exits non-zero for an execution failure. The runner rejects invalid or
  trailing JSON, unsupported schema, non-finite metrics, outcome/success
  mismatch, metric/task mismatches and output over 1 MiB; timeouts are reported
  honestly and cancellation terminates the adapter process group so children do
  not outlive the trial.
- `POST /api/v1/benchmarks/{benchmark}/adapter-check` (CLI `benchmark
  adapter-check <benchmark> [--command ...] [--arg ...] [--working-dir ...]
  [--env key=value] [--task-id ...] [--task-set ...] [--probe-timeout-ms n]`)
  runs the describe probe under `probe_timeout_ms` (100–120000, default 10000)
  and returns readiness, adapter identity/version, tasks, capabilities and
  issues. The CLI exits non-zero when `ready` is false.
- `adapters/reference_adapter.py` is a local conformance fixture implementing
  both operations and tasks `echo`/`echo-fail` (set
  `REFERENCE_ADAPTER_NOT_READY=1` to simulate a missing dependency). It is a
  contract fixture, not an upstream score.
- Adapters own their reset, isolation and resource cleanup. Do not add an adapter
  that shells out to unpinned downloads or claims availability without a live
  qualification.

## Model controllers

`ollama-browser` is the first model-backed controller kind. It runs the
turn-based playground fixtures (`2048`, `minesweeper`) through the same managed
browser session and oracle but asks a local Ollama chat model for one validated
JSON action per turn instead of using a scripted policy:

```json
{
  "id": "local-mistral",
  "kind": "ollama-browser",
  "options": {
    "endpoint": "http://127.0.0.1:11434",
    "model": "mistral-nemo:12b-instruct-q4km",
    "max_tokens": 32,
    "timeout_ms": 60000,
    "temperature": 0,
    "max_moves": 5,
    "prompt_style": "direct",
    "history": 0
  }
}
```

- `backend` selects the model API: `ollama` (default, `/api/chat` and `/api/tags`)
  or `openai` (OpenAI-compatible `/v1/chat/completions` and `/v1/models`,
  including `llama-server`/`llama` aliases). With `openai`, endpoint defaults to
  `http://127.0.0.1:8080`; images are sent as `data:image/jpeg;base64,...`
  content parts, `temperature`/`max_tokens`/`seed` map to OpenAI fields,
  `thinking` maps to `chat_template_kwargs.enable_thinking`, and `<think>`
  blocks are stripped before JSON parsing. Single-model OpenAI-compatible
  servers (such as a loaded `llama-server`) accept a request alias even when
  `/v1/models` exposes only the loaded blob name.
- `Gate` fails the arm before trials when the endpoint is unreachable or the
  model is not present in `/api/tags`, so an unavailable local model is an
  honest `gate_failed` arm, never a hidden scripted fallback. On the `openai`
  backend Gate probes `/v1/models`; multi-model servers require the requested
  model name, while a single loaded model is accepted as authoritative.
- The model receives only compact synthetic game state and the legal action
  vocabulary. Its response must parse to one JSON action and pass the same
  legality validation the page will enforce. One invalid response gets one
  corrective retry with the validation error; a second invalid response fails
  the trial instead of substituting a policy.
- `max_moves` is a page-enforced turn budget for screening long games cheaply
  (2048 reports the tile reached; minesweeper reports completion rate when the
  budget ends). `max_tokens` bounds each completion. `temperature` defaults to
  0; `seed` is optional for deterministic sampling.
- `prompt_style` selects a declared prompt variant (`direct` or `guided`, where
  `guided` asks the model to weigh the fixture's declared heuristics silently
  before answering) and `history` includes the last 0–8 actions in the next
  prompt. Both values are recorded in trial evidence so a prompt/memory
  configuration is reproducible and comparable as data.
- Every model call records `inference_calls`, `input_tokens`, `output_tokens`
  and wall time on the trial/arm, and the recommendation aggregation includes
  them, so a model configuration is compared on quality, latency and token cost
  rather than score alone.
- The first request after a model is unloaded pays the Ollama cold load
  (observed ~16 s for `mistral-nemo:12b-instruct-q4km` on this host); a warm
  decision is ~0.3 s. Keep `timeout_ms` above the cold-load tail when running a
  cold experiment, or warm the model first.

Model, prompt and graph controllers remain versioned controller specs; the
prompt template (`prompt_style`), memory (`history`), graph topology and
verification nodes can join the same experiment contract as data without
changing benchmark owners.

## Configurable graph controller

`graph-browser` runs a declared graph of typed components against frame
playground fixtures (`reaction-time`, `aim-trainer`, `whack-a-mole`,
`typing-test`, `chrome-dino`, `flappy-bird`, `pong`) and turn-based fixtures
(`2048`, `minesweeper`). The topology is data on the controller spec
(`options.graph`) and is validated before any trial: node ids are unique, inputs
reference declared upstream nodes, conditions are valid and the graph is
acyclic, and every graph has a policy node and an executor node. Click frame
graphs use the visual component set (`observer.frame` →
`detector.color|detector.blob|detector.vlm` → optional `tracker.linear` →
`policy.reactive|policy.tracker` → `executor.browser`), `typing-test` uses the
OCR component set (`observer.frame` → `observer.ocr` → `policy.text` →
`executor.browser`), and `chrome-dino`, `flappy-bird` and `pong` use the
continuous-control set (`observer.frame` → `detector.color|detector.blob|detector.gap`
and two `tracker.linear` chains → `policy.control` → `executor.browser`);
turn-based graphs use the oracle/state component set. Mixing the sets fails closed at Gate. The catalog response
exposes the component vocabulary under `graph_components`.

| Component type | Family | Purpose |
| --- | --- | --- |
| `observer.oracle` | observation | Read the current fixture state map. |
| `observer.frame` | observation | Capture the current browser frame as an image observation (frame fixtures). |
| `observer.ocr` | perception | Run local tesseract OCR over a bounded frame ROI and return text, lines, word boxes, confidence and duration; config `roi`, `language`, `psm`, `scale`, `min_confidence`, `timeout_ms`. |
| `detector.color` | perception | Scan declared regions/offsets for a declarative RGB threshold predicate and return the first matching center. |
| `detector.blob` | perception | Scan a bounded frame ROI for connected color-matching pixel components (`stride`, `min_pixels`, optional `roi`, `select` `largest|leftmost|rightmost|topmost|bottommost`) and return the selected blob centroid, area and bounding box. Predicates support RGB bounds and red/green/blue channel-difference gates including `min_red_over_blue`. |
| `detector.gap` | perception | Scan vertical columns in a bounded frame ROI for vertical gaps between color-matching obstacle runs and return one gap ahead (`x`, `y`, `gap_top`, `gap_bottom`, `gap_height`, `bbox`); config `predicate`, optional `stride`, `roi`, `min_pixels`, `after_x` (ignore obstacles passed behind this logical x) and `skip` (0–3; select a later visible gap for lookahead). |
| `detector.vlm` | perception | Normalize the frame to logical 800×600, send it to the configured local vision model (Ollama or OpenAI-compatible `llama-server`) and return validated structured detection (`mode` `presence` or `point`, `coordinates` `logical` or `normalized_1000`) with one corrective retry, image payload, per-node calls/tokens and latency. Point mode can snap a coarse VLM point to a local color blob via `refine` + `refine_radius`/`refine_stride`/`refine_min_pixels`. Requires controller `backend`/`model`/`endpoint` and a non-empty `prompt`. |
| `tracker.linear` | tracking | Track a detector target across ticks with exponential velocity smoothing, jump resets, staleness handling and bounded look-ahead prediction (`smoothing`, `horizon_ms`, `reset_distance`, `stale_ms`). Repeated identical observations within `stale_ms` keep the previous velocity and do not count as fresh samples, so slow/stale frame sources do not collapse prediction. |
| `transformer.project` | transform | Keep the configured fields (`fields`); reject missing fields. |
| `memory.recent` | memory | Return the last N executed actions (`max` 0–8, default 4). |
| `policy.heuristic` | policy | Deterministic solver; reports `confident` when the move is a certain deduction. |
| `policy.ollama` | policy | Local model decision (Ollama or OpenAI-compatible `llama-server`) with validated JSON action; `prompt_style` `direct`/`guided`, optional `history_input`. |
| `policy.reactive` | policy | Convert a detector result into a click at the detector center or configured fixed `click` point, otherwise wait; optional `cooldown_ms` uses node state to throttle repeated clicks. |
| `policy.tracker` | policy | Convert a `tracker.linear` result into a click at observed or predicted coordinates; supports `target` `observed`/`predicted`, `min_samples` warm-up and `cooldown_ms`. |
| `policy.text` | policy | Convert an `observer.ocr` result into a typed `text` action after `trim`/`collapse` normalization, optional focus `click` point and `max_chars` bound. |
| `policy.control` | policy | Compare target tracker coordinates (observed or predicted) with actuator tracker coordinates (`actuator` `observed|predicted`) on `axis` x/y and emit a bounded `key` action toward the target with `deadband`, optional `max_delta` range, `trigger` `both|positive|negative`, optional bounded `preview_bias` toward a third `tracker.linear` preview input, configurable negative/positive keys and `cooldown_ms`; requires two `tracker.linear` inputs (target then actuator), optional third preview. |
| `router.rule` | routing | Select a route from ordered declarative field conditions with a default. |
| `select.first` | routing | Take the first non-nil input, optionally matching a declarative `predicate`. |
| `verifier.action` | verification | Validate and canonicalize a decision against the live observation. |
| `executor.browser` | execution | Perform the canonical coordinate-free action through the managed browser. |

Nodes may declare `when` guards referencing an upstream node, so a cascade can
skip a model node entirely on a confident deterministic turn without paying an
inference call. `policy.ollama` is only probed by Gate when a graph contains one;
a heuristic-only graph needs no model option. Every trial records per-node
executions, skips, errors, calls, tokens and duration under
`evidence.graph.nodes` plus per-tick totals under `evidence.graph`, so
architectures are compared on quality, latency and work by component.

```yaml
# cascade-2048.yaml
output: execute
nodes:
  - {id: state, type: observer.oracle}
  - id: project
    type: transformer.project
    inputs: [state]
    config: {fields: [grid]}
  - id: fast
    type: policy.heuristic
    inputs: [project]
  - id: route
    type: router.rule
    inputs: [fast]
    config:
      rules:
        - {field: confident, op: equals, value: true, route: heuristic}
      default: model
  - id: slow
    type: policy.ollama
    inputs: [project]
    when: {input: route, op: equals, value: model}
  - id: choose
    type: select.first
    inputs: [fast, slow]
    config:
      predicate: {field: confident, op: equals, value: true}
  - {id: verify, type: verifier.action, inputs: [choose]}
  - {id: execute, type: executor.browser, inputs: [verify]}
```

```bash
device-control benchmark run 2048 --graph cascade-2048.yaml --model mistral-nemo:12b-instruct-q4km --max-moves 20 --no-watch
```

### Visual frame graphs

Frame graphs read pixels only: `observer.frame` returns an image observation,
`detector.color` checks declared logical 800×600 regions (`center`,
`offsets`, `min_matches`) against inclusive RGB thresholds (`min_*`/`max_*`
and `min_*_over_*` difference gates), `detector.blob` scans an ROI for
connected color-matching components and returns the largest blob centroid/bbox,
and `policy.reactive` emits `wait` or a coordinate `click` for the executor.
An optional `tracker.linear` node between detector and policy maintains target
velocity across ticks, resets on teleports, reports staleness and emits
observed/predicted coordinates for `policy.tracker`. The color detector reports
the matched region center, so the same component serves a single fixed target
and a multi-region whack-a-mole board; the blob detector serves randomly placed
or moving targets without declared coordinates. `detector.blob` `select` picks
the nearest/leftmost/rightmost/topmost/bottommost component for multi-obstacle
scenes, and `detector.gap` finds the nearest vertical navigation gap between
colored obstacle runs. `typing-test` instead runs `observer.ocr` over the
displayed prompt ROI and `policy.text` submits the recognized sentence after an
optional focus click. `pong` runs two blob chains (amber ball and white left
paddle) into trackers; `policy.control` compares the predicted ball `y` with
the tracked paddle `y` and emits `ArrowUp`/`ArrowDown` keys through the frame
host's canonical `key` action. `chrome-dino` tracks the green runner and the
leftmost brown obstacle, jumping with a positive range window; `flappy-bird`
tracks the blue bird and the next green gap center and uses negative-trigger
`ArrowUp` flapping with actuator prediction to compensate for capture latency.
Typing graphs reject click/control nodes, control graphs reject OCR/click
policies, and click graphs reject OCR/text/control nodes, so fixture and
component sets fail closed. No oracle state is read by the frame pipeline.

```yaml
# reaction-visual.yaml
output: execute
nodes:
  - {id: frame, type: observer.frame}
  - id: detect
    type: detector.color
    inputs: [frame]
    config:
      regions:
        - center: [400, 300]
          offsets: [[-80, -50], [80, -50], [-80, 50], [80, 50], [-50, -20]]
          min_matches: 3
      predicate: {min_green: 111, min_green_over_red: 31, min_green_over_blue: 31}
  - {id: click, type: policy.reactive, inputs: [detect]}
  - {id: execute, type: executor.browser, inputs: [click]}
```

```bash
device-control benchmark run reaction-time --graph reaction-visual.yaml --poll-ms 5 --no-watch
```

Live on the restarted scenario: the reaction-time visual graph measured
**62.6 ms** over 113 zero-error ticks (1 click, 0 inference calls), the
whack-a-mole visual graph (9 declared regions, `cooldown_ms=80`) reached **9
hits / 0 misses, 6.44 hits/sec** over 151 zero-error ticks and 1.61 s wall, and
the aim-trainer pixel graph (`observer.frame` → `detector.blob` →
`tracker.linear` → `policy.tracker`, `stride=6`, `cooldown_ms=80`) reached **10
hits / 0 misses, 13.46 targets/sec** in 0.78 s with zero node errors and zero
inference calls. The typing-test OCR graph (`observer.frame` → `observer.ocr`
over ROI `[10,60,780,160]`, `psm=6`, `scale=2` → `policy.text` with focus
`[400,328]` → `executor.browser`) passed all four sentence seeds: accuracy 1.0,
one tick, two actions, zero node errors/inference calls, OCR about 111–114 ms.
The original 10,762–12,468 WPM figures were a timer-clamp artifact; with the
fixture timer corrected to start at fixture boot the live OCR graph measures
2,260.95 WPM over 224 ms end-to-end (D-166). The pong continuous-control graph (amber ball blob +
white paddle blob → linear trackers with `horizon_ms=100`, `stride=4` →
`policy.control` deadband 14/cooldown 25 ms → key executor) returned **10/10
serves (100%)** in 19.2 s over 1,592 zero-error ticks and 321 key actions with
zero inference calls. The Dino continuous-control graph (green runner + leftmost
brown obstacle blob → trackers → range/direction-gated `policy.control` with
`deadband=10`, `max_delta=120`, `trigger=positive`, `cooldown_ms=80`) passed
all **6/6 obstacles** in 3/3 live trials at 5.6–5.9 s over 472–506 ticks with
26–29 actions and score 767–777, zero node errors/inference; experiment
`0bbc43b3-c5d8-4f11-a586-b63d0a402a85`. The Flappy continuous-control graph
(blue bird blob + `detector.gap` green pipe gap → trackers with
`horizon_ms=80`, `actuator=predicted`, `deadband=53`, `trigger=negative`,
`cooldown_ms=60` → `ArrowUp`) passed **6/6 obstacles** in 3/3 live trials at
9.9–10.6 s over 854–893 ticks with 19–23 actions and zero node errors/inference; experiment
`9fe2956f-cd20-4489-9814-315525b3e085`. Actuator prediction and the tuned
deadband compensate for screenshot capture latency instead of over-flapping on
stale frames. The reaction-time VLM graph (`detector.vlm` presence
prompt over `observer.frame` → reactive click at `[400,300]`) succeeded live
with local `qwen3-vl:4b`: 1 action, 2 ticks, 3 inference calls
(3,640 input / 270 output tokens), zero node errors and 30,352 ms reaction on
this host because the Ollama vision projector runs without GPU offload. The
same graph with faster local vision model `qwen3.5:4b` (thinking disabled)
succeeded in 14,424 ms with 2 ticks, 2 calls, 2,635/16 tokens, 1 action and
zero node errors. Live point mode with `detector.vlm` (`coordinates:
normalized_1000`), `qwen3.5:4b` and a blue-target refine predicate solved
`aim-trainer`: **10 hits / 0 misses, accuracy 1.0**, 10 actions/calls, 5,900
input / 219 output tokens, zero node errors, 0.14 targets/sec (81.9 s) in
experiment `7e29823f-20bb-4970-bf23-51584c10f417`. Raw frames are normalized
from device-pixel resolution (commonly 1600×1200 at 2× DPR) to logical 800×600
before inference. Per-node executions/errors and tick totals are recorded in
`evidence.graph`.

**GPU-backed local VLM backend.** On this host Ollama deliberately launches
vision runners with `--no-mmproj-offload` whenever free GPU memory is at or
below 10 GiB (upstream `shouldDisableMMProjOffload`), which leaves the
projector on CPU (~7–8 s/image for `qwen3.5:4b`, ~20 s for `qwen3-vl:4b`). The
same installed `lib/ollama/llama-server` exposes an OpenAI-compatible API and
can load the projector on CUDA directly when the Ollama CUDA backend is on the
process environment. Launch it separately (not through Ollama) with the model
out of Ollama memory:

```bash
LIB="$HOME/.vrooli/artifacts/ollama/0.30.10/ollama_linux_amd64/lib/ollama"
MODEL="$HOME/.local/share/vrooli/resources/ollama/models/blobs/sha256-81fb60c7daa80fc1123380b98970b320ae233409f0f71a72ed7b9b0d62f40490"
CUDA_VISIBLE_DEVICES=0 \
GGML_BACKEND_PATH="$LIB/cuda_v13/libggml-cuda.so" \
LD_LIBRARY_PATH="$LIB:$LIB/cuda_v13" \
OLLAMA_LIBRARY_PATH="$LIB" \
"$LIB/llama-server" --model "$MODEL" --mmproj "$MODEL" \
  --port 11555 --host 127.0.0.1 --offline -c 8192 -np 1 \
  --jinja --reasoning off --reasoning-budget 0 \
  --flash-attn on -b 1024 -ub 1024 --keep 4
```

Then point Device Control at it with `--backend openai --endpoint
http://127.0.0.1:11555 --model qwen3.5:4b --thinking false`. Use `--jinja`
(the model template) and `--reasoning off --reasoning-budget 0`: the older
`--no-jinja --chat-template chatml` combination worked for simple presence
prompts but stalled longer point-mode generations. Live on the restarted
scenario: reaction-time VLM presence solved **3/3 trials at median 275.2 ms**
(343.5 / 275.2 / 203.9 ms; 10–17 calls; zero node errors), experiment
`641e41f1-ecda-4cf2-8103-6a4fa744e92a`; aim-trainer point mode with
`normalized_1000` coordinates and blue-target refinement solved **3/3 trials
with 10 hits / 0 misses, accuracy 1.0**, 10 actions/calls, 5,910 input /
219–220 output tokens, zero node errors at **2.55–3.79 targets/sec** (2.97–4.34
s) in experiment `2a1f10b3-411a-47d1-b68f-432dee004a0b` — about 20× faster
than the CPU-Ollama projector.

Device Control now manages this local server lifecycle through
`device-control benchmark local-vlm [status|start|stop]` and API endpoints
`GET /api/v1/benchmarks/local-vlm`, `POST .../local-vlm/start` and
`POST .../local-vlm/stop`. Start auto-discovers the newest installed
`lib/ollama/llama-server` plus CUDA backend (or accepts `--lib-dir`), resolves
the model blob (`--model-blob` / `DEVICE_CONTROL_LOCAL_VLM_MODEL_BLOB`),
checks port availability and minimum free GPU memory (default 4,600 MiB,
`--min-free-mib`), launches detached with the required CUDA environment,
`--jinja --reasoning off --reasoning-budget 0` and a configurable context
window (`--context-size`, 512–32768, default 8192), waits for `/health`, and
persists pid/state/log under `~/.vrooli/state/device-control`. Status rechecks
process liveness and health (so it survives API restarts); stop terminates the
process group with bounded fallback to SIGKILL and clears state. Invalid
artifacts, port conflicts, insufficient GPU memory and unhealthy existing
processes fail closed with explicit reasons. Live managed-lifecycle
verification: start detected 5,049 MiB free GPU, launched pid 1800284 and
reported healthy; the VLM point aim graph then passed 3/3 trials with 10 hits /
0 misses, 2.58–2.78 targets/sec in 4.10–4.29 s, 10 calls, 5,910/219–220 tokens
and zero errors (experiment `569c96f8-82ce-42e4-9cdf-5952249785f8`); stop
returned `stopped:true` and health/status confirmed the server gone. Under
concurrent host VRAM pressure (4,577 MiB free but only ~3.72 GiB free in the
shared ledger), an explicit `context_size=4096`,
`min_free_gpu_mib=3400` start admitted claim `clm-af6e85fe17a779bdfbdd6df7c3556d54`
(3.32 GiB granted, 4.01 GiB observed), reported healthy pid 4185989 /
supervisor 4185861, answered a direct `/v1/chat/completions` request with
`OK`, and stopped cleanly with the claim, processes, and state removed
(D-128). The default min-free guard stays conservative; operators choose a
smaller context/reservation explicitly when a constrained GPU window is
acceptable.

Slow model controllers can set controller option `trial_timeout_ms`
(100–600,000 ms) to override the benchmark protocol timeout for that arm; the
live VLM run used 90,000 ms while the default reaction-time timeout is 15,000
ms. Invalid overrides fail closed during request validation.

## Experiment and early stopping

`POST /api/v1/benchmarks/experiments` declares `benchmarks`, `controllers`
(`id`, `kind`, optional `version`/`labels`, `options`), an optional `seed`, an
optional `context` object and an `EarlyStopPolicy`. The runner creates one arm per benchmark × controller pair
and screens them in rounds:

| Rule | Behavior |
| --- | --- |
| Hard gate | Before any trial, `Gate` must pass. A failed gate stops the arm with `gate_failed` and zero trials. |
| `min_trials` | Minimum observations before target, below-target or halving decisions. |
| `max_trials` | Per-arm ceiling; defaults to the benchmark's `protocol.trials`. |
| `target` | Uses the benchmark metric's target unless overridden. Once the median of passed trials meets target and no trial has failed, the arm stops with `target_met`. |
| `patience` + `stop_below_target` | After `min_trials`, consecutive rounds below target stop the arm with `below_target`. |
| `max_failures` | Failed or invalid trials stop the arm with `too_many_failures`; failures stay in the denominator. |
| `eta` + successive halving | After a round where every active arm has `min_trials`, keep `ceil(active / eta)` best arms by metric and stop the rest with `dominated`. Larger `eta` eliminates more arms. |
| Budgets | `max_total_trials`, `max_wall_ms`, `max_actions` and `max_cost_micros` stop remaining arms with `budget_exhausted`. |
| `stop_when_target_met` | Can be disabled when a config must finish its full trial count to measure variance. |

Per-arm results keep every trial, including failures, and report
`metric_median`, `metric_p95`, `best_metric`, `success_rate`, `actions`,
`wall_ms`, `actions_per_second` and `cost_micros`. Metric statistics and
`valid_trials` use passed trials only; failed, error, timeout and invalid trials
remain in the success-rate denominator and on their trial records. A winner is
selected only from arms with at least one passed measurement; an unmeasured or
failed arm never wins, and failed trials cannot satisfy `target_met`.

Experiments accept an optional `workers` integer (1–16, default 1; CLI
`--workers`). Each screening wave schedules at most one trial per active arm, so
early-stop decisions on an arm always use completed results, while independent
arms execute concurrently across worker slots. Executors that own per-session
state receive the zero-based slot on `TrialSpec.Worker`; the scripted managed
browser opens and reuses one isolated browser session per slot and closes them
all when the experiment ends. Results are applied and events emitted in
deterministic scheduling order regardless of completion timing, keeping SSE
sequences, winner selection and persisted records reproducible. The normalised
worker count is recorded in `experiment.environment.workers`. Global
`max_total_trials` counts all in-flight tasks in a wave; wall, action and cost
budgets are checked before each wave, so a concurrent wave can overshoot a very
tight action or cost budget by the trials already in flight.

Every finished experiment also computes a **Pareto frontier** per benchmark
(`pareto_frontier`) over the primary metric, success rate, wall time, cost and
action count. An arm on the frontier is not dominated on all axes by another
measured arm. This keeps useful trade-offs visible — a fast lower-scoring
configuration and a slower high-scoring one can both remain candidates for a
router instead of forcing one scalar winner.

Events (`experiment_started`, `trial_started`, `trial_finished`, `arm_stopped`,
`experiment_finished`) stream over SSE at
`/api/v1/benchmarks/experiments/{id}/events` with a monotonic `sequence` and
`Last-Event-ID` replay. The final experiment is persisted in
`device_control_benchmark_experiments`; a process restart marks stale `running`
rows `interrupted` rather than showing them live.

```bash
device-control benchmark playground --open
device-control benchmark run reaction-time --controller scripted-browser --no-watch
device-control benchmark experiment \
  --benchmark reaction-time --benchmark 2048 --benchmark minesweeper \
  --controller frame=scripted-browser,observation=frame \
  --controller oracle=scripted-browser,observation=oracle \
  --controller ext=external-command,command=/path/to/adapter,args=--suite,args=demo \
  --min-trials 1 --max-trials 5 --patience 1 --eta 2 --workers 4
device-control benchmark adapter-check osworld --command /path/to/osworld-adapter --task-set smoke
device-control benchmark watch <experiment-id>
device-control benchmark get <experiment-id>
```

All routes require the local operator or an authorized operator session. The
playground page and oracle endpoints are the only public routes and carry no
portal, device or account authority.

## Optimization search spaces

`POST /api/v1/benchmarks/optimize` (CLI `device-control benchmark optimize
(--space <file> | --preset <id>)`; Studio Optimization search) turns a declared
search space into ordinary controller arms and runs them through the same
experiment/early-stop engine. A preset is just a catalog-resolved `space` plus
target benchmarks, and `--benchmark` can override those targets. Dimensions vary
declared flat controller options, or set a nested location in `base.options`
with `path` using dot-separated map keys and either numeric indexes or `id`
fields inside arrays. This makes graph-browser architectures searchable as
data: node config (`graph.nodes.slow.config.prompt_style`), memory limits
(`graph.nodes.history.config.max`), router guards/defaults
(`graph.nodes.route.config.rules.0.value`) and node types can be varied
without a new controller branch. Candidates are deep-copied so the base graph
is never mutated; malformed paths fail closed before any trial, while graph
semantics still validate at the graph controller gate. The optimizer samples
the cartesian product with `grid` or seeded `random` sampling, deduplicates
combinations, bounds candidate count (default 32, maximum 256) and records the
full space size plus whether the cap truncated it. Each candidate gets a stable
id (`<base-id>-001`, …) and option labels; the experiment stores the
`optimization` summary (including any `path`) so a result can be traced to its
space.

```yaml
# reaction-search.yaml
id: reaction-grid
base:
  kind: scripted-browser
  options:
    observation: frame
dimensions:
  - option: observation
    values: [frame, oracle]
  - option: poll_ms
    values: [5, 25]
sampler: grid
max_candidates: 4
```

```bash
device-control benchmark optimize --space reaction-search.yaml   --benchmark reaction-time --min-trials 1 --max-trials 5 --patience 1 --eta 2
device-control benchmark optimize --preset 2048-simulated-depth --min-trials 1 --max-trials 1 --seed 11
```

A graph topology search reuses the same document shape and targets nested
locations with `path`:

```yaml
# graph-guard-search.yaml
id: cascade-guard-search
base:
  kind: graph-browser
  options:
    graph: {output: execute, nodes: [...]}
    model: mistral-nemo:12b-instruct-q4km
    max_moves: 2
dimensions:
  - option: route_guard
    path: graph.nodes.route.config.rules.0.value
    values: [true, false]
max_candidates: 2
```

A structural graph search declares named `variants` whose `operations` mutate a
deep copy of the graph document at `path` (default `graph`) before scalar
dimensions are overlaid. Supported operations are `add_node`, `remove_node`,
`set_inputs` and `set_output`; added/removed nodes, rewired inputs and the final
graph are validated fail-closed before trials. Variants multiply the search
space and are labeled (`labels.variant`), and the normalized variants are stored
in the persisted optimization summary.

```yaml
# aim-structural-space.yaml
id: aim-visual-structural
base:
  kind: graph-browser
  options:
    poll_ms: 5
    graph: {output: execute, nodes: [...]}
variants:
  - option: direct
    operations:
      - {op: set_inputs, id: execute, inputs: [click]}
  - option: tracked
    operations:
      - op: add_node
        node: {id: track, type: tracker.linear, inputs: [detect]}
      - op: add_node
        node: {id: click_track, type: policy.tracker, inputs: [track]}
      - {op: set_inputs, id: execute, inputs: [click_track]}
      - {op: remove_node, id: click}
max_candidates: 8
```

Live on the restarted scenario, this structural search ran both topologies on
`aim-trainer`: `direct` (frame→blob→reactive→execute) reached 13.34 targets/s
and `tracked` (frame→blob→tracker→tracker-policy→execute) reached 13.26
targets/s, both 10 hits / 0 misses with zero errors and zero inference, and the
optimizer selected `aim-visual-001` (direct).

The file may be YAML or JSON, or a full optimization request containing `space`,
`benchmarks` and `policy`; CLI flags override those fields. A search space never
changes the benchmark owner or creates a hidden controller: unknown base kinds,
duplicate dimensions/destinations/variant options, non-scalar values, malformed
paths, unsupported or invalid structural operations, invalid final graphs,
invalid samplers and out-of-range caps fail closed before any trial runs.

## Offline observation replay

Trials can record a durable observation trace for cheap offline evaluation
without rerunning the browser or device. Set `record_trace: true` on a
`scripted-browser` controller using `observation: frame` for `reaction-time` or
`whack-a-mole`; other combinations fail closed. Each frame trace stores up to 32
observations (a deterministic per-label reservoir of up to 16 positive and 16
negative frames), each a bounded JPEG data URL (`<=128 KiB`) with its fixture
phase, oracle label, dimensions, byte count and SHA-256. The reservoir keeps
rare ready/mole frames even across long negative runs.

All eight turn-based fixtures record ordered state traces when
`record_trace: true` is set on `scripted-browser` (`graph-browser` and
`ollama-browser` also record on `2048`/`minesweeper`): up to 512 entries (each
<=64 KiB encoded), each storing the observed fixture state map and the canonical
action chosen from it. Actions are directions for `2048`/`snake`,
`reveal`/`flag` plus row/col for `minesweeper`, and lowercase action names
(`space`, `up`/`down`/`left`/`right`, `wait`, or lane keys `d/f/j/k`) for the
timing/control games. `2048`, `chrome-dino`, `pong`, `tetris` and
`minesweeper` record every decision including `wait`; cooldown/timing games
(`snake`, `flappy-bird`, `rhythm`) record the states and keys where an action
was actually pressed so wall-clock cooldown is not misrepresented as a state
decision. `TrialResult.Evidence` records `trace_id` and `trace_entries`. Other
fixtures or controller kinds fail closed.

Traces persist in `device_control_benchmark_traces`; replay evaluations persist
in `device_control_benchmark_replays`. The operator API and CLI expose them:

```text
GET  /api/v1/benchmarks/traces?experiment_id=<id>
GET  /api/v1/benchmarks/traces/{id}
POST /api/v1/benchmarks/traces/{id}/replay   {"detectors": ["green-target"]}
GET  /api/v1/benchmarks/replays?trace_id=<id>

device-control benchmark traces [--experiment-id <id>] [--limit 20]
device-control benchmark trace <trace-id>
device-control benchmark replay <trace-id> [--detector green-target] [--policy heuristic-2048]
```

The catalog returns `replay_detectors`: `green-target` (reaction-time ready
region) and `brown-mole` (whack-a-mole sprite), plus `replay_policies`:
`heuristic-2048` (deterministic expectimax direction),
`deduction-minesweeper` (constraint deduction with lowest-risk fallback),
`heuristic-snake` (BFS-to-food with flood safety), `heuristic-chrome-dino`
(jump when an obstacle enters jump range), `heuristic-flappy-bird` (flap when
below the gap center), `heuristic-pong` (intercept prediction within 14 px),
`heuristic-tetris` (rotation/target-column placement plan) and
`heuristic-rhythm` (press the due lane key). Replay dispatches by trace
source:

- Frame traces decode every recorded frame, run the requested detector
  (default: all declared for the fixture), compare its decision with the
  recorded oracle label and report `entries`, `scored`, `true_positive`,
  `false_positive`, `true_negative`, `false_negative`, `decode_errors`,
  `accuracy`, `precision`, `recall`, `mean_latency_ms`, `p95_latency_ms` and
  bounded per-entry predictions.
- State traces run the requested state policy (default: all declared for the
  fixture) over every recorded state map and report `entries`, `scored`,
  `matched`, `mismatched`, `errors`, `action_agreement`, `mean_latency_ms`,
  `p95_latency_ms` and bounded predictions comparing recorded and predicted
  canonical actions. Request `{"policies": ["heuristic-2048"]}` (CLI
  `--policy`) selects state policies.

An optional **Ollama model policy** can be scored offline with no browser or
device call. On a state trace it evaluates decisions over the recorded states:

```json
{
  "model": {
    "id": "ollama-guided",
    "options": {
      "endpoint": "http://127.0.0.1:11434",
      "model": "mistral-nemo:12b-instruct-q4km",
      "prompt_style": "guided",
      "history": 1,
      "max_tokens": 32,
      "timeout_ms": 60000,
      "temperature": 0
    }
  }
}
```

The model option vocabulary is the `ollama-browser` vocabulary (including
`backend: ollama|openai`). The policy is probed with `/api/tags` or `/v1/models`
before scoring, receives each recorded state plus up to
`history` recorded prior actions, validates JSON actions with the same
one-corrective-retry contract as the live model controller, and reports
`kind: "ollama"`, model/prompt/history, `inference_calls`, `input_tokens`,
`output_tokens`, action agreement and end-to-end model decision latency. When
`model` is set without named `policies`, only the model policy runs; named
policies plus `model` evaluate both.

A declared **agent graph** can also be replayed over recorded states, reusing the
same `graph-browser` document and component handlers without a browser:

```json
{
  "graphs": [{
    "id": "heuristic-graph",
    "spec": {
      "output": "execute",
      "nodes": [
        {"id": "state", "type": "observer.oracle"},
        {"id": "project", "type": "transformer.project", "inputs": ["state"], "config": {"fields": ["grid"]}},
        {"id": "fast", "type": "policy.heuristic", "inputs": ["project"]},
        {"id": "verify", "type": "verifier.action", "inputs": ["fast"]},
        {"id": "execute", "type": "executor.browser", "inputs": ["verify"]}
      ]
    }
  }]
}
```

Graph replay runs each recorded state through the graph's real observer,
transformer, memory, policy, router, verifier and execution wiring; the replay
executor captures the canonical action instead of pressing keys or clicking.
Results appear in `graphs` with action agreement, matched/mismatched/errors,
mean/p95 latency, `ticks`, `duration_micros` and per-node executions/skips/
errors/duration/calls/tokens. When the graph contains `policy.ollama`, pass
`options` (`endpoint`, `model`, `prompt_style`, ...) exactly as for live
`graph-browser`; the model is probed and token/call counts are reported.
`memory.recent` reads the recorded prior actions. When `graphs` is declared
without named `policies`, only the graphs run. CLI `benchmark replay <trace-id>
--graph <yaml|json>` accepts repeatable graph files; model flags populate graph
options when `--graph` is used.

On a frame trace the same `model` declaration runs an **Ollama vision detector**
over the recorded JPEG frames. The fixture-specific prompt asks the model to
classify whether the target is ready (`reaction-time`) or a brown mole is
visible (`whack-a-mole`) and to answer `{"positive": true|false}`; invalid
responses get one corrective retry. Results appear in `results` with
`kind: "ollama-vision"`, model/prompt, inference calls, input/output tokens,
confusion counts, `model_errors`, accuracy/precision/recall and per-frame
decision latency. When `model` is declared without named `detectors`, only the
vision model runs; named detectors plus `model` evaluate both. `max_tokens` must
leave room for the JSON answer on thinking models: live `qwen3-vl:4b` with a
24-token cap spent the budget on reasoning and returned no JSON (10 model
errors), while 256 tokens produced 10/10 scored decisions. CLI flags mirror the
declaration (`--backend`, `--model`, `--model-id`, `--endpoint`,
`--prompt-style`, `--history`, `--temperature`, `--max-tokens`,
`--timeout-ms`, `--seed`).

An unknown or wrong-fixture evaluator, a detector on a state trace, a policy on
a frame trace, an empty trace, or a missing trace fails closed; replay never
contacts a browser, device or model endpoint.

Labels are the fixture's declared state at frame capture time. A frame captured
while the browser compositor is still painting the new state can disagree with
the logical oracle state; that disagreement is reported honestly as detector
error, which is itself evidence about visual-vs-logical observation lag. Model-
backed perception detectors and policies are planned extensions of the same
trace/replay contract.

## Closed-loop deterministic simulation

Offline replay compares a policy with actions recorded on earlier states, so it
cannot tell what would have happened under different choices. The simulator
vocabulary (`simulators` in the catalog) supplies deterministic Go models of
the eight turn-based fixtures and runs policies or actions closed-loop with no
browser or device:

| Fixture | Model | Notes |
| --- | --- | --- |
| `2048` | turn-based | 4x4 sliding tiles, fixture mulberry32 tile draws, 250-move default limit (override with `max_moves`). |
| `minesweeper` | turn-based | 8x8/10 mines, fixture mine placement order and first-click safety; optional `max_moves` turn budget. |
| `snake` | turn-based | 20x15 grid; one decision advances one 110 ms tick; **wait** advances without turning. |
| `chrome-dino` | tick-25ms | One 25 ms physics tick per decision; `space` jumps when grounded, `wait` does nothing. |
| `flappy-bird` | tick-25ms | One 25 ms tick per decision; `space` sets flap velocity, `wait` falls. |
| `pong` | tick-25ms | One 25 ms tick per decision with wall bounces, serves and 32 px paddle steps. |
| `tetris` | input-driven | 10x20 board, fixture piece bag-free spawn, rotation/offsets, locks and line clears; wall-clock gravity is not modeled so steps are discrete inputs. |
| `rhythm` | tick-20ms | Virtual 20 ms clock against eight seeded note windows; lane keys hit within ±250 ms. |

Simulation request modes are explicit and fail closed when mixed:

```json
{"fixture": "2048", "policies": ["heuristic-2048"], "seeds": [1, 2, 3]}
{"fixture": "snake", "seed": 7, "actions": [{"action": "right"}, {"action": "down"}]}
{"trace_id": "<state-trace-id>"}
```

- **Policy mode** runs declared `replay_policies` over one or more seeds. Seeds
  are explicit (`seeds`) or derived from `seed` (default `1`) and `trials`
  (1-64); a policy receives the same state map the browser fixture publishes
  and its decision latency is measured separately from simulation work.
- **Actions mode** steps one explicit action array through the seeded model
  and reports invalid actions, no-op actions and the closed-loop outcome
  (`actions_exhausted` if the script ends before the fixture finishes).
- **Trace mode** loads a stored state trace, rebuilds the fixture from its
  recorded `seed` (or an explicit `seed`; traces without either fail closed)
  and replays its recorded actions through fixture dynamics. It reports
  `state_compared`, `state_matched`, `state_match_rate` and the first
  `recorded`/`simulated` state divergence, plus the model's own
  `success`/`reason`/`metric`. Wall-clock-dependent continuous fixtures may
  diverge from browser tick sampling; the reported match rate is honest.

Each trial records `success`, `reason`, primary `metric`, `steps`, `actions`,
`invalid_actions`, `noop_actions`, `decision_errors`, decision mean/p95
latency, `final_state` and fixture details. Policy summaries aggregate
`trials`, `successes`, `success_rate`, `metric_median`, `metric_mean`,
direction-aware `best_metric`, `mean_steps` and decision latency. Runs persist
in `device_control_benchmark_simulations`:

```text
GET  /api/v1/benchmarks/simulations?fixture=<fixture>&limit=20
POST /api/v1/benchmarks/simulations
GET  /api/v1/benchmarks/simulations/{id}

device-control benchmark simulate --fixture 2048 --policy heuristic-2048 --seeds 1,2,3
device-control benchmark simulate --trace <state-trace-id>
device-control benchmark simulate --fixture snake --seed 7 --actions '[{"action":"right"}]'
device-control benchmark simulations [--fixture <fixture>] [--limit 20]
device-control benchmark simulation <simulation-id>
```

The `simulated-policy` controller kind (`policy`, `max_steps`, `max_moves`
options) plugs the same models into the ordinary experiment engine as an
offline `TrialExecutor`: no managed browser or base URL is required, trial
seeds come from the experiment engine, metrics/success/budgets feed early
stopping and Pareto frontiers, and every trial records simulation evidence.
Gate rejects unsupported fixtures, wrong-fixture policies and invalid budgets
before any trial. CLI `benchmark run <fixture> --controller simulated-policy
--max-moves <n>` exposes the same path; `experiment`/`optimize` accept
`--controller sim=simulated-policy,policy=<id>,max_moves=<n>,max_steps=<n>`.

Closed-loop trace replay is also a fixture-fidelity check. Replaying a live
241-entry `2048` trace (seed 108057) originally diverged on the first move and
exposed two browser fixture bugs: the legal-move probe mutated the board while
checking directions, and the vertical branch reversed ArrowDown twice. With
the fixture fixed, the same live trace replays 241/241 states with 1.0 state
agreement, the same max tile (512) and the same outcome; a live minesweeper
trace (seed 108274) matches 2/2 states and the same `0.0185` completion metric.
Readers should still expect wall-clock continuous-fixture traces to report
divergence honestly where browser tick sampling cannot be reproduced.

## Evidence-backed routing

`GET /api/v1/benchmarks/{benchmark}/route` (CLI `device-control benchmark route
<benchmark>`) consumes the measured recommendations and applies hard eligibility
constraints before selecting the best remaining configuration. Constraints are
never traded against score:

| Constraint | Eligibility gate |
| --- | --- |
| `max_wall_ms` | Average measured wall time per trial must be ≤ the cap. |
| `max_cost_micros` | Average measured cost per trial must be ≤ the cap. |
| `max_inference_calls` | Average inference calls per trial must be ≤ the cap. |
| `min_success_rate` | Measured passed-trial ratio must be ≥ the floor. |
| `require_target` | Median metric must meet the benchmark target (requires a declared target). |
| `allowed_kinds` / `excluded_kinds` | Controller kind must satisfy both lists. |

The decision reports `routed`, `selected`, `best_known`, `eligible`, every
`rejected` configuration with its reasons, `metric_gap` and `relative_gap`
against the best measured configuration, and `evaluated_at`. When no measured
configuration satisfies the constraints the response is `routed: false` with
the rejection evidence, never a fallback to an unmeasured or unsafe arm.

```bash
device-control benchmark route reaction-time --max-wall-ms 2000 --min-success-rate 0.8 --require-target
```

### Context-scoped evidence

An experiment may declare a bounded `context` object (up to 16 non-empty
key/value pairs; e.g. `platform`, `application`, `task`, `hardware`). The
context is stored on the experiment snapshot and identifies the measurement
scope without changing the benchmark owner or controller. `benchmark route`
accepts `context=key=value,key=value` (API) or repeatable `--context key=value`
(CLI): only experiments whose context contains **every** requested pair
contribute evidence, and recommendations/routing are computed over that
filtered set. A request with no matching context returns `routed:false` and a
reason naming the context, never fallback to unrelated evidence. The global
catalog recommendations remain aggregated across all contexts; route without a
context keeps the global ranking.

```bash
device-control benchmark run 2048 --graph cascade-2048.yaml --context platform=linux --context app=chromium --no-watch
device-control benchmark route 2048 --context platform=linux --context app=chromium
```

### Held-out task sets and router-gap evaluation

Held-out task sets are declared in the catalog (including operator overlays) or
supplied inline. A task set names context selectors rather than controller
branches:

```yaml
task_sets:
  - id: simulated-context-holdout-v1
    description: Held-out split for turn-based policy routing.
    train: {split: train}
    holdout: {split: holdout}
    strip_context_keys: [split]
```

An experiment matching `holdout` is **always** excluded from router training,
even if it also matches `train`. Evaluation tasks are the distinct
`(benchmark, context)` pairs observed in held-out experiments with valid
measurements. `strip_context_keys` removes scope-only keys (such as `split`)
from task context before exact/nearest features and task ids are derived;
evidence matching still uses the full stored context. Optional `benchmarks`
restricts a task set to declared benchmarks.

`POST /api/v1/benchmarks/route-evaluations` (CLI `device-control benchmark
evaluate-router`) fits each declared policy only on training evidence, predicts
a configuration for every held-out task, then scores the selected configuration
against the best eligible configuration measured on that held-out task under
the same hard `RouteConstraints` gates:

| Policy kind | Selection rule | Deployable |
| --- | --- | --- |
| `global` | Best eligible configuration for the benchmark across all training evidence, ignoring context. | yes |
| `context-exact` | Best eligible configuration measured for the exact task context in training; falls back to `global`. | yes |
| `context-nearest` | Similarity-weighted metric across training tasks for the same benchmark, using Jaccard overlap of context `key=value` pairs; falls back to `global` when no training task shares context. | yes |
| `context-tree` | Learn a deterministic decision tree over context `key=value` splits from training tasks; each leaf selects the configuration with the best mean normalized metric reward (missing or ineligible measurements count as zero). Options: `max_depth` 0–8 (default 3), `min_samples` 1–64 (default 2). | yes |
| `context-linucb` | Fit a ridge linear contextual bandit (LinUCB) per configuration over binary context `key=value` features; select the highest predicted normalized reward plus exploration bonus. Options: `alpha` 0–10 (default 0.2), `ridge` (default 1.0), `max_features` 1–256 (default 64). | yes |
| `rules` | First declared rule whose `when` key/value pairs all match the task context selects its `config_key` if measured and eligible in training evidence; unmatched tasks fall back to `global`. | yes |
| `oracle` | Best eligible configuration measured on the held-out task itself; gap is zero by construction and it is **not deployable** (it sees held-out outcomes). | no |

Policies default to `global`, `context-exact`, `context-nearest`,
`context-tree`, `context-linucb` and `oracle`. Learned policies report their
fitted `models` keyed by benchmark inside each policy evaluation (`context-tree`
includes the tree structure, depth, samples and candidates; `context-linucb`
includes the feature list, feature count and hyperparameters). Each evaluation
reports per-policy `tasks`, `routed`, `covered`, `uncovered`,
`unrouted`, `scored`, `optimal_selections`, `optimal_rate`, `coverage_rate`,
`constraint_violations`, `mean_metric_gap`, `mean_relative_gap`,
`max_relative_gap`, and per-task `selection_source`, `chosen_config_key`,
`chosen_controller`, held-out `selected`, `best_known`, `chosen_eligible`,
`metric_gap`, `relative_gap`, `optimal` and a reason. A selected configuration
that was never measured on the held-out task is honestly `uncovered`; one that
violates a held-out constraint is a `constraint_violations` entry with no gap
score, never optimal. Results persist in
`device_control_benchmark_route_evaluations` and are listed/read with
`GET /api/v1/benchmarks/route-evaluations[?task_set_id=...]` and
`GET /api/v1/benchmarks/route-evaluations/{id}` (CLI `benchmark
router-evaluations` / `benchmark router-evaluation <id>`).

```bash
device-control benchmark experiment --benchmark 2048 \
  --controller small=simulated-policy,policy=heuristic-2048,max_moves=40 \
  --controller large=simulated-policy,policy=heuristic-2048,max_moves=120 \
  --context platform=linux --context app=chromium --context split=train --no-watch
device-control benchmark experiment --benchmark 2048 \
  --controller small=simulated-policy,policy=heuristic-2048,max_moves=40 \
  --controller large=simulated-policy,policy=heuristic-2048,max_moves=120 \
  --context platform=macos --context app=safari --context split=holdout --no-watch
device-control benchmark evaluate-router --task-set simulated-context-holdout-v1 --benchmark 2048
# rules policies use --request route-evaluation.yaml (JSON or YAML)
device-control benchmark evaluate-router --request route-evaluation.yaml
```

### Runtime policy routing

A deployable policy can also be applied to a new task context without a
held-out task set. `POST /api/v1/benchmarks/{benchmark}/route-policy` (CLI
`device-control benchmark route-policy <benchmark>`) accepts:

```json
{
  "policy": {"kind": "context-nearest"},
  "context": {"platform": "linux", "app": "chromium"},
  "constraints": {"max_wall_ms": 2000},
  "task_set_id": "simulated-context-holdout-v1"
}
```

The policy chooses from stored training evidence using the same selection
logic and hard eligibility gates as evaluation. When `task_set_id` is supplied,
its `train` selector is required, its `holdout` evidence is excluded and its
`strip_context_keys` are applied; otherwise all stored evidence is eligible
with optional inline `strip_context_keys`. The decision reports `decision_id`, `routed`,
`selected`, `selected_config_key`, `selection_source` (`global`,
`context-exact`, `context-nearest`, `context-tree`, `context-linucb`, `rules`
or a `*-fallback`), optional `rule_index`, the chosen configuration's training
`evidence`, optional fitted `model` for learned policies, `reason` and
`evaluated_at`. `oracle` is refused as non-deployable, and a policy that finds
no eligible training configuration returns `routed:false` with the reason. Every
runtime decision is persisted with the exact policy, context, constraints and
selection so live outcomes can be attached later.
Apply a rules policy with `--request route-policy.yaml` or pass `--policy
<kind>`, `--context key=value`, `--task-set <id>` and the same hard-constraint
flags as `benchmark route`.

### Live router feedback and adaptive state

Held-out evaluation remains reproducible against stored experiment evidence;
live routing adapts from explicit outcomes attached to persisted decisions.

1. `route-policy` returns a durable `decision_id`. Decisions are readable
   through `GET /api/v1/benchmarks/route-decisions[/{id}]` (CLI
   `route-decision` / `route-decisions`).
2. `POST /api/v1/benchmarks/route-feedback` (CLI `benchmark route-feedback
   --decision <id> --metric <value>`, or `--failed` for an unsuccessful
   outcome) records the observed benchmark metric plus optional wall time,
   actions, cost, inference calls, tokens and note. The decision owns the
   benchmark, policy, context, constraints and selected configuration.
3. Feedback is scored against the best eligible configuration known for that
   benchmark and context under the same constraints. It stores `reward` in
   `[0,1]`, `regret = 1 - reward`, optional `metric_gap`/`relative_gap`,
   `optimal`, the best-known configuration/metric, a per-stream
   `model_version` and the fitted `model` returned after refitting learned
   policies. Failures record reward 0 / regret 1 without fabricating a metric.
4. Successful measured feedback joins runtime training evidence for the same
   benchmark and task-set scope (live target contexts inherit the task set's
   train selector; explicit holdout-matching contexts remain excluded).
   Context-dependent policies and learned `context-tree`/`context-linucb`
   models therefore refit from prior evidence plus live outcomes. Failures
   inform adaptive state and regret but never create fake measurements.
5. `GET /api/v1/benchmarks/route-feedback[/{id}]` (CLI `router-feedbacks` /
   `router-feedback`) replays the outcome stream. `GET
   /api/v1/benchmarks/router-state` (CLI `router-state`) groups feedback by
   `(benchmark, policy id, task set)` and reports observations, successes,
   failures, optimal rate, mean reward, cumulative/mean regret, mean gaps,
   latest model version/model, and drift comparing recent versus preceding
   windows (`drift_window`, default 5, bounded 1–50): `improving` when recent
   regret fell, `degrading` when it rose, `stable` within tolerance, and
   `insufficient` until two full windows exist.

Feedback is live operational evidence, not held-out benchmark evidence: held-out
router evaluation never reads the feedback stream, so historical evaluation
remains reproducible while production routing adapts.

Automatic capture closes the live execution side of the loop (D-114). A flow
run may include top-level `route: {decision_id, metric?, note?}` (CLI `flow run
--route-decision ... [--route-metric ...] [--route-note ...]`), and an
agent-session delegated run accepts the same `route` object (CLI
`agent-session run` flags). The decision is resolved before any device action;
unknown/unrouted decisions fail closed, and preview flows or dry runs refuse
capture. At completion the control owner records source/source-id, success,
wall time, actions, and (for sessions) inference calls/tokens/cost into D-102
feedback. The benchmark task score is supplied as `route.metric` because
execution telemetry cannot invent a comparable benchmark score; failures record
without a metric. The flow result and session run summary retain
`route_capture` with the feedback id/reward/regret/model version or an explicit
capture error, and a capture failure never hides the device outcome. Feedback
persists `source`/`source_id` and is idempotent for the same
`(decision, source, source_id)` retry.

A persisted route decision can also drive the benchmark execution itself
(D-115): `POST /api/v1/benchmarks/experiments` accepts
`route_decision_id` and optional `route_note` (CLI `benchmark route-run
<decision-id>`). The decision owns the single benchmark, selected controller
and task context; conflicting benchmark/controller/context fields are rejected
and unknown/unrouted decisions fail closed. The ordinary experiment engine and
early-stop policy run that arm; on completion the arm's median metric and
telemetry are recorded automatically as D-102 feedback with
`source=benchmark-experiment`, `source_id=<experiment id>`, and the experiment
reports `route_capture`. Because the original experiment is already persisted
evidence, benchmark-derived feedback is not converted into a duplicate
synthetic experiment during model refit.

Selected configurations can also apply to live agent sessions (D-117). A
route decision annotates `runtime` when its selected controller kind is
`agent-session` and `runtime_error` when the controller is benchmark-only and
cannot drive a live session. `agent-session` controllers declare the typed
runtime settings `planning_mode`, `observation_preference`, `max_iterations`,
`max_duration_ms`, `planner_timeout_ms` (100–120000 ms),
`planner_max_output_tokens` (8–4096) and `navigation_memory` (`auto` or
`disabled`); unknown options, wrong types or out-of-vocabulary values fail
closed. Model/provider/backend/endpoint options remain unsupported because the
ai-gateway owns provider and model selection; they fail closed with an explicit
`runtime_error` rather than silently running a different configuration. A
`graph` runtime is accepted only when it validates as a live agent graph
(D-127): the catalog's `live_graph_components` lists `observer.world`,
`observer.semantics`, `memory.recent`, `transformer.project`,
`policy.semantic`, `policy.rules`, `policy.gateway`, `router.rule`,
`select.first` and `verifier.action`, plus the shared pixel-only frame
vocabulary `observer.frame`, `observer.ocr`, `detector.color`, `detector.blob`,
`detector.gap`, `tracker.linear`, `policy.reactive`, `policy.tracker`,
`policy.control`, `policy.text`, `bridge.plan` (D-129) and `detector.visual`
(D-130). Pixel components come from one domain-neutral `internal/framegraph`
package reused by benchmark frame graphs and live sessions; `bridge.plan` turns
the shared typed action map into one `AgentPlan` envelope (click -> normalized
`tap` point, key with an explicit platform `key_map`, text, or an unconfident
wait for fallback). A focused text action is staged across two ticks (D-132):
the bridge first emits a normalized tap at the focus, then emits the text on
the next tick only when the policy still proposes the same focus; a changed
focus, wait, click, key or unfocused text clears the stage. This keeps one
typed plan per tick while letting live OCR/typing graphs reuse the shared
`observer.ocr` -> `policy.text` components. `detector.visual` consumes one
`observer.frame` and grounds
a natural-language `target` (or `from_goal=true`) through the same ai-gateway
`locate.visual` resolver used by flow target resolution, returning logical
coordinates, bbox, normalized bounds, confidence, provider/model and rung;
unresolved or unavailable routes return `found=false` with a bounded reason so
a declarative fallback can run. Provider/model selection stays gateway-owned,
and the resolver call is recorded as a gateway-using graph. The local
`locate.visual` Ollama route uses the dedicated `vision.locate` role
(`qwen3.5:4b`, normalized_1000 coordinates, D-131) after `qwen3-vl:4b` proved
to emit thinking-only text under the gateway's thinking-disabled generate
path. Live qualification (D-130/D-131): on Moto G7 with
`observation_preference=image-only`, an eight-node visual graph
(`observer.world`, `policy.rules`, `observer.frame`, `detector.visual`,
`policy.reactive`, `bridge.plan`, `select.first`, `verifier.action`) grounded
"the Settings gear icon" in 8.13 s (1 gateway call, confidence 0.95), bridged
the click to a normalized tap, verified `com.android.settings` foreground and
passed in 18.45 s with `goal_verified=true`, one action attempt/completion and
one planner call (session `ff069829-499e-467d-93a4-8c0cc44f2a9f`, run
`d5c81b88-ffc9-44f8-b391-58cebf3afb64`). Re-qualification after D-132/D-134
used graph-owned completion and visual inference attribution (D-134): session
`28034dfb-971b-4d50-b0f7-008171c58723`, run
`999c62bc-e352-4101-8f10-2ec83a3432b6` passed in 29.69 s with one tap,
`inference_calls=1`, and recorded `locate.visual` evidence for provider
`ollama`, model `qwen3.5:4b`, 759 input / 44 output tokens, one provider call
and 19.998 s latency (`selected`, zero cost).
Live OCR/typing qualification (D-132): on Moto G7 Chrome with an 800x600-local
test page, session `9d0c5a70-a17c-46ec-9d6f-561342c3ce27`, run
`804fcb24-61a1-46ab-a760-b0040bc152aa` ran an eight-node graph
(`observer.world`, `policy.rules`, `observer.frame`, `observer.ocr`,
`policy.text` with focus, `bridge.plan`, `select.first`, `verifier.action`).
The first tick OCR'd the visible heading and emitted a normalized focus tap;
the second emitted the same OCR text as a typed `text` plan; the third graph
tick returned `goal_met` and independently verified `com.android.chrome`.
The run completed `passed` with `goal_verified=true` in 10.35 s, two action
attempts/completions, three planner calls, two OCR executions, zero node errors
and zero inference calls; the resulting input screenshot OCR read `HELLO`.
Managed browser targets join the same live device path through
`browser:<target-uuid>` (D-135): a narrow strategy adapter maps target
JPEG frames/state and lease-scoped tap/key/text into the shared device
contract, and the control service opens/refreshes the target on session
create, observe, act and run. Live qualification on managed target
`a9e1ede6-c4c3-4a87-8448-39c84402a23f` at 800x600, session
`00ed2397-5f4d-42f7-a82c-0d868d6df951`, run
`6c60927f-be25-453c-a74f-1462aeeb5cee` passed the same OCR/typing graph in
335 ms with two actions, three ticks, two OCR executions, zero errors or
inference and input OCR `HELLO`. After an API restart the restored suspended
session reopened the retained target at its saved URL via resume/observe and
run `af9239d4-cdd3-44f0-8f0d-32c7280c3682` passed in 400 ms.
Managed browser targets also expose normalized accessibility semantics through
the shared semantic snapshot/element `Ref` contract and `SemanticRefActuator`
(D-136). `strategy/browsertarget` advertises `semantic-tree` and
`semantic-target`; semantic-target execution activates a unique actionable
accessibility ref under claim/release and falls back to visual grounding when
the target is absent. Live on the same target at
`http://127.0.0.1:18081/browser-semantic.html`, session
`fc2c191d-0253-4254-a7d5-2b25333fd3ea`, run
`73d0c875-6361-4876-bec5-e299fd38332b` passed a semantic-only
`observer.semantics`/`policy.semantic` graph in 114 ms with one action, two
planner calls, zero inference and `goal_verified=true`; frame OCR confirmed
`Done`/`ACTIVATED`. After API restart and page reload, run
`7fbe2d22-98c3-4157-a708-8f7d4cdafa30` passed in 118 ms.
Approved host-desktop turns also expose the same live graph vocabulary
through the signed desktop helper (D-137). The `desktop-agent` strategy binds
`host-desktop` only when a current `DesktopAgentTurn` grant is verified for
the caller's Agent Manager run, reuses that turn's held lease, consumes
single-use frame revisions for tap/navigation keys, and fails closed with
explicit approval guidance otherwise. A signed-helper Xvfb integration graph
`observer.frame` → `policy.rules` normalized tap → `verifier.action` passed
in 37 ms (`goal_verified=true`, 1 action, 2 planner calls, 0 inference;
pointer verified at `320,240`). For the local operator, `desktop-local` uses the signed helper directly with
no Agent Manager turn or share prompt required (D-138). Live run
`aefeea5b-0d82-4147-aac4-e0bf7ba4af6c` passed `observer.frame → policy.rules
ArrowUp → verifier.action` in 4,407 ms (`goal_verified=true`, 0 inference) and
released the desktop claim (`driver=idle`).

Graphs run one tick per agent iteration
inside the bounded control loop; observation capture, policy/confirmation
checks, leases, action execution and independent terminal verification remain
owned by the control loop, while the graph's `verifier.action` rejects any
plan whose step kind is not currently declared. `policy.gateway` delegates to
the service planner without selecting a provider or model, and at most one
gateway node may appear per graph. A configured graph also owns terminal
completion (D-133): only its `goal_met` result can satisfy an operator
assertion; the control loop does not auto-verify after one graph action, so an
assertion already true before the action cannot credit that action with
completion. Every tick records per-node executions,
skips, errors, duration and inference usage in agent stage metrics and live
device benchmark evidence; unsupported node types, configs or topologies fail
closed at runtime resolution and produce an explicit `runtime_error` on route
decisions. Live qualification (D-129): with `observation_preference: image-only`, an
eight-node frame graph (`observer.world`, `policy.rules`, `observer.frame`,
`detector.blob`, `policy.reactive`, `bridge.plan`, `select.first`,
`verifier.action`) detected the Settings icon from a fresh Moto G7 frame,
bridged the blob click to a normalized tap, independently verified the Settings
foreground package on the next iteration and finished with `goal_verified=true`
(one action attempt/completion, one planner call, zero inference calls,
11.36 s; session `eea49a10-9bbd-4040-bcad-a0194b5ff9bb`, run
`5e458dd5-a2f1-479d-ab5c-218318936479`). An
`agent-session run` bound to a route decision resolves the selected runtime
before any device action, rejects conflicts with explicit run settings, applies
the final values through the existing policy bounds and per-run planner context,
and records the effective runtime on the run summary and `run_started` event.
The planner timeout and output-token cap apply only to that run's gateway calls
(`GatewayPlanner` stays shared and immutable), and `navigation_memory: disabled`
bypasses confirmed navigation-graph lookup before any graph query. When a live
graph is configured it owns planning for that run (typed direct shortcuts and
the decision-controller fallback do not preempt it), and `planning_mode` must
remain `automatic`. Flows still bind decisions for outcome capture only,
because they execute their own steps rather than the agent planner.

## Local VLM capacity arbitration (D-119)

`benchmark local-vlm` runs its CUDA llama-server under a detached supervisor
that owns both the process and the shared host capacity ledger claim (D-120).
The API launches the supervisor as a re-execution of its own binary in a
separate process group. The supervisor admits a renewable service-tier,
no-reclaim VRAM reservation sized from `min_free_gpu_mib`; denial fails before
any server process or state file is created. It checks port and free GPU
memory, starts llama-server, waits for health, persists state (`supervisor_pid`,
`socket_path`, server PID, `capacity_claim_id` / `capacity_claim_bytes` /
`capacity_gpu`) atomically, and serves status/stop over a private Unix socket.
Status and Start reattach to a surviving supervisor after an API restart
without re-admitting; Stop asks the supervisor to terminate the server, release
the claim and exit, with process-group cleanup as a fallback. On Linux the
child also receives `Pdeathsig` so supervisor death cannot orphan it. Scenario
shutdown stops the supervisor and its claim. The explicit free-GPU preflight
remains a second guard after admission.

## Live device benchmarks and telemetry metrics (D-118)

The `device` family declares live tasks executed by the bounded agent runtime.
A live task has a `goal` and exactly one independently verified terminal
assertion (`expect_foreground_package`, `expect_selected_control`, or
`expect_screen_state`); success is never self-reported by a model. Available
device benchmarks must declare a telemetry metric source (`wall_ms`,
`actions_per_second`, or `inference_calls`) and reset `home` or `none`. The
built-in tasks on `surface: android` are `android-open-settings`,
`android-open-wifi-settings`, `android-open-display-settings`,
`android-open-accessibility-settings`, `android-open-sound-settings`,
`android-open-battery-settings`, `android-open-storage-settings`,
`android-open-app-settings`, `android-open-security-settings`,
`android-open-location-settings` and `android-open-about-settings`
(`metric.source=wall_ms`, target 5,000 ms, reset home). Settings-page tasks require independent page-title
evidence in the top action-bar region after normalizing Unicode hyphens and
spaces, so a same-named root-menu row cannot satisfy the assertion. A snapshot
clipped by an unrelated long label or later row is still usable when the early
title evidence is intact; missing title evidence fails closed. Direct settings
routes targeting the phone Settings package request fresh post-action
semantics and retry readback for every page-proof route. The seven newer
settings goals (`sound`, `battery`, `storage`, `apps`, `security`, `location`,
`about`) use the same allowlisted settings action map, direct typed route,
top-region page-title proof, and honest captured setup for the external
activity intent. All eleven tasks passed live on the Moto G7 in experiment
`671d479e-ace1-4bdc-803f-327c72b86ce1` with `goal_verified=true` on every trial.

`agent-session` is an available controller kind for device benchmarks. Gate
validates the task/controller/metric/reset and resolves a reachable device from
Device Control's actionable inventory by surface; Execute resets to home when
declared, runs the agent loop with `planning_mode`, `observation_preference`,
`max_iterations` and `max_duration_ms`, records the selected device and stage
telemetry in trial evidence, and derives the trial metric from telemetry.
`routecapture` carries the benchmark metric `source`; flows and agent-session
runs derive the score from wall time, actions per second or inference calls when
the caller omits `route.metric`, while a caller-supplied metric still wins.
Benchmarks without a telemetry source continue to require an explicit metric.

## Configurations, routing and the larger runtime

A controller spec is the seed of a versioned configuration document. The
intended runtime treats observation providers, action providers, perception,
memory, planning, verification, scheduling and resource limits as configurable
components, not just model and prompt choices. An experiment arm can reference
a versioned configuration declaration; the same benchmark declarations and
early-stopping policy then screen graphs, specialists or router policies without
changing the benchmark owner.

The benchmark data is also the feedback loop for a router; `benchmark route` is
the first measured-evidence implementation of this loop over the globally
aggregated recommendations:

1. Record the context (platform, application, task class, available
   observation/action providers, hardware and locality), the exact controller
   configuration, and the measured outcome (success, primary metric, wall time,
   actions, observation calls, inference calls and cost).
2. Keep failed and invalid attempts in the record; a fast failed route is not an
   improvement.
3. Start with declared rules (deterministic first, then decision model, then
   bounded planner), move to a benchmark-derived lookup or decision tree, and
   consider contextual bandits only after the measurements are repeatable.
4. Score routing by the gap between the selected configuration and the best
   measured configuration for that task, not by average latency alone. Keep
   safety, privacy and permission constraints as hard eligibility gates outside
   the performance trade-off.

Results include a reproducibility envelope (`environment`: host OS/architecture,
host name, catalog version, and build identity when present) alongside the
request, seed, trials and stop reasons.

## Adding a benchmark

1. Add or overlay the declaration in the catalog with metric direction,
   protocol, level, target and the implied controller.
2. For a playground entry, implement the game page and oracle hooks in
   `playground.html`, add its fixture to `ValidatePlaygroundBenchmark`, and
   implement its scripted controller branch in `runner.go` /
   `playground_games.go`. Expose a deterministic layout/state contract; never
   infer clickability from a picture unless the controller is specifically a
   visual one.
3. For an external entry, implement the configured adapter executable against
   the `vrooli.device-control.benchmark-adapter/v1` contract (both `trial` and
   `describe`), prove it with `benchmark adapter-check` and a conformance
   fixture, overlay `status: available` with `adapter_command`, and prove reset,
   independent outcome reading and cancellation on a controlled fixture before
   enabling it.
4. Add catalog, controller and early-stop tests; measure one live trial on the
   real target and record the target/build/seed with the result.

## Limits

The live qualification covers the local managed browser on this host and the
twelve local fixtures, plus the `ollama-browser` controller on `2048` and
`minesweeper` with the local `mistral-nemo:12b-instruct-q4km` model. External
suites remain declarations until an operator configures an adapter and
qualifies it. The scripted controllers measure the browser input/observation
path and planning/execution baselines; `ollama-browser` measures a real local
model's decisions on turn-based fixtures. Optimization and routing operate over
the globally aggregated recommendations with optional context-scoped evidence;
parallel workers, context-scoped routing, configurable graph/component
composition, offline frame-observation replay, turn-based recorded-state
decision replay and closed-loop deterministic simulation are implemented on the
same declarations and experiment engine. Closed-loop trace replay also
qualified and fixed two live `2048` fixture bugs (D-097). Studio exposes the catalog, embedded
playground, recommendations and recent experiments at `/benchmarks`; search
spaces are authored through the API/CLI declaration. Offline deterministic
policies/detectors for all twelve playground fixtures, Ollama state/vision
models and declared agent graphs over recorded states are implemented; the
simulator covers the eight turn-based fixtures and can be screened through the
`simulated-policy` controller. Held-out task-set splits, declared router
policies (`global`, `context-exact`, `context-nearest`, `context-tree`,
`context-linucb`, `rules`, `oracle`) and gap-to-best evaluation are implemented
over stored experiment evidence (D-099, D-101).
Live qualification on the restarted scenario ran matched simulated-policy
training/holdout experiments (`2048` small `max_moves=40` metric 32 vs large
`max_moves=120` metric 128): `global`, `context-exact`, `context-nearest` and
`oracle` selected the held-out winner (gap 0) across two held-out contexts
(`linux/chromium`, `macos/safari`), while a declared `rules` policy deliberately
selecting the smaller configuration reported `mean_metric_gap=96`,
`mean_relative_gap=0.75` and `oracle` gap 0. Evaluation + persistence completed
in 19 ms for two tasks. Default evaluation now includes fitted `context-tree`
and `context-linucb` models; on the same 2048 evidence both selected the
held-out winner with gap 0 (`context-tree` root leaf depth 0, 2 samples/2
candidates; `context-linucb` 4 context feature pairs), and `route-policy`
returned the fitted tree/LinUCB model in 0.02 s. Runtime application of
evaluated policies (`route-policy` / D-100), learned router policies (D-101)
and live feedback/adaptive state (D-102) are implemented. Live qualification on
the restarted scenario routed a `rules-small` decision to `sim-small`, then
recorded ten outcomes: five with metric 32 produced gap 96 / relative 0.75 /
reward 0.25 / regret 0.75, and five with metric 128 produced gap 0 / reward 1 /
regret 0; `router-state` reported 10 observations, mean regret 0.375, cumulative
regret 3.75, recent regret 0, previous regret 0.75, `regret_drift=-0.75` and
`drift=improving` in 0.02 s. A `context-linucb` decision feedback returned a
refitted model with version 1 and 2 training samples in 0.02 s. Remaining
extension work includes hybrid feature/bandit models and physical-device
qualification beyond the qualified wireless Moto G7 session/projector path.
Graph-level search dimensions are implemented (D-103): live on the restarted
scenario, a `cascade-guard-live-warm` search varied
`graph.nodes.route.config.rules.0.value` over `[true,false]` on `2048`
(`max_moves=2`, local `mistral-nemo:12b-instruct-q4km`): both arms reached
metric 4; guard `true` skipped `policy.ollama` on both ticks (0 calls/tokens,
159 ms) while guard `false` executed it twice (2 calls, 201 input / 12 output
tokens, 654 ms); the optimizer selected `cascade-001`. Visual frame graph
components are implemented (D-104): live reaction-time and whack-a-mole graphs
ran on the managed browser at 62.6 ms / 113 ticks and 6.44 hits/s / 151 ticks
respectively, all zero errors and zero inference calls. Blob detection, linear
tracking and aim-trainer frame graphs (D-105) are live: the pixel-only graph
reached 10 hits / 0 misses at 13.46 targets/sec with zero errors/inference.
Structural graph search variants (D-106) are live: the optimizer compared
direct blob-reactive and blob-tracker topologies on aim-trainer (13.34 vs 13.26
targets/sec, both 10/0) and selected the direct variant. OCR perception and
typed-action frame graphs (D-107) are live: the typing-test OCR graph solved
all four sentence seeds at accuracy 1.0 with zero errors/inference and
111–114 ms OCR latency. Continuous keyboard control with live moving-target
prediction (D-108) is live: the pong dual-blob/tracker/control graph returned
10/10 serves (100%) in 19.2 s with 1,592 zero-error ticks and 321 actions. VLM
perception (D-109) is live: `qwen3-vl:4b` detected and clicked the
reaction-time target in 30.35 s (2 ticks, 3 calls, 3,640/270 tokens, zero node
errors), with the latency traced to the host's non-offloaded vision projector.
Normalized 0–1000 grounding, logical-frame normalization, point refinement and
thinking control followed (D-110): `qwen3.5:4b` presence succeeded at 14.42 s,
and point mode solved aim-trainer 10/0 (accuracy 1.0, 10 calls, 5,900/219
tokens, zero node errors). Moving-target continuous control beyond Pong (D-111)
is live: Dino passed 6/6 obstacles in 3/3 trials (score 767–777, 5.6–5.9 s,
zero errors/inference) and Flappy passed 6/6 in 3/3 trials (9.9–10.6 s, zero
errors/inference) using pixel-only `detector.blob`/`detector.gap`, actuator
prediction, and range/directional `policy.control`. GPU-backed local VLM
inference (D-112) is live via the OpenAI-compatible backend: reaction-time
presence 3/3 at median 275.2 ms and aim-trainer point mode 3/3 10/0 at
2.55–3.79 targets/sec (~20× faster than the CPU-Ollama path).

## Cross-References

[Architecture](ARCHITECTURE.md) · [Flows](FLOWS.md) · [Performance](../internal/PERFORMANCE.md) · [Testing](../internal/TESTING.md) · [CLI reference](../reference/cli-commands.md)

### Measure the signed browser path

Run this opt-in integration test from the repository root with the installed
CLI, a signed Agent Manager run and the local managed browser.

```bash
VROOLI_TEST_MANAGED_BROWSER=1 go test ./internal/cli/browseraccess -run '^TestSequenceLive$' -v -count=1
```

For each operation, the same isolated page receives four blocks of ten events
in single, batch, batch, single order. Its title records every button ID. The
test checks the entire event history after each block and requires complete
batch receipts. Opening, observing and closing are outside the timer. The
reported rate includes CLI startup, dispatch and evidence. Output bytes
measure response volume. They do not estimate model tokens or bills.

For managed actions, the sequence receipt sums time spent resolving the
profile, running the session (including instruction authorization and driver
transport), and recording evidence in microseconds. Locking and trace work
are outside those three measurements. Treat missing timings as unavailable.
Use the paired reaction fixtures separately for perception and reaction time.
