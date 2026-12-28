---
name: "device-control"
description: "Browse or test a local scenario, access a shared Chrome tab, start an isolated Android emulator, control an authorized desktop, TV or phone, inspect app state, capture media, run local device benchmarks or replay a device flow."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["browser", "chrome", "agent", "tv", "turn-on-tv", "press-home", "home-screen", "google-tv", "android", "desktop", "emulator", "phone", "screenshot", "screen-recording", "open-app", "wake-tv", "test-on-device", "adb", "volume", "benchmark", "benchmarks"]
  icon: "play"
  status: "active"
  revision: 85
  createdAt: "2026-09-04T00:00:00Z"
  updatedAt: "2026-12-24T05:29:00Z"
  requires:
    scenarios: ["device-control", "program-runtime", "vrooli-memory"]
    commands: ["device-control", "program-runtime", "vrooli-memory", "ajv"]
  learning:
    scope: "device-control-usage"
    capture: "every attempt"
  origin:
    kind: "authored"
---
## Tools focus: Device Control

Start with the surface the user actually intends. Then read **one** reference
for that surface instead of scanning every command. The API's `device surface`
read also returns the exact transport `guidance` and `references`; prefer those
when they exist.

| Intended surface | First move | Reference to read next |
|---|---|---|
| Browser, local scenario or website research | Read `browser-agent-access` for target selection and `device-control.browser-do-task` for batched actions and checks | [browser](references/browser.md) |
| Clean isolated Android guest | `device-control agent emulator --json` under the current Agent Manager identity | [android](references/android.md) |
| Requested desktop on this machine with local operator access | `device-control device discover --scope desktop --json`, then `device-control agent-session create host-desktop --goal "<requested task>" --modality state --json` | [desktop](references/desktop.md) |
| Reviewed desktop turn for a specific Web Console run | `device-control agent attach host-desktop --json` (operator must approve) | [desktop](references/desktop.md) |
| Physical phone, TV, Cast receiver or fleet device | `device-control device list --all --json`, then `device-control device surface "<id-or-unique-name>" --json` | [physical devices](references/physical-devices.md) |
| Device goal or workflow | Use `device-control.run-goal` for a deterministic action or `device-control.do-task` for a bounded delegated goal | [goals, flows and programs](references/goals-flows-programs.md) |

For a website verification report, load
`prompt-manager skill read verify-website`. For unfamiliar modalities read
`docs/reference/capabilities.md`; for capability repairs use
`device-control-improve`; for exact arguments use
`docs/reference/cli-commands.md`.

### First call on an unfamiliar target

```bash
device-control device surface "<exact-id-or-unique-name>" --json
```

Add `--state` for a bounded live state read. The surface reports executable flow
steps, observation modalities, live follow commands, every gap with its fix,
measured capture profiles, and transport guidance. Do not assume a transport has
a frame, semantic tree, logs or a writable property; read what it declares.

Then act with the cheapest reliable route: `device-control device tap` for one
known control, `device-control device run` for a goal with a free deterministic
route, `device-control device follow` for live observation, and
`device-control.do-task` only when bounded inference is actually needed. Read
the reference for the chosen surface for the full command table.

### Authority and safety

- An ordinary signed Agent Manager run can use a fresh browser or isolated
  Android guest without scanning hardware or asking the operator to pair a
  device. Existing tabs, authenticated profiles and physical targets require
  their own authorization.
- Never approve your own turn on an operator's device. Leave credentials,
  consent and sensitive account decisions to the operator. If the operator
  takes control, wait for them to return it and attach again.
- Read and validate the physical test-access policy
  (`scenarios/device-control/.vrooli/device-test-access-policy.json`) before
  physical tests; an unlisted device needs an explicit Connect/Defer answer.
- Never drive raw ADB or remote control protocols, manufacture a lease, expose
  renderer control, or place secrets in flows or memory. Never label a dry run
  as successful actuation. Stop on uncertain delivery and observe the
  destination before another write.
- A fast acknowledgement does not prove the requested state. Completion
  requires an independently observed terminal assertion.
- For multi-step interactive work, use a persistent `device-control
  agent-session` instead of repeated one-shot calls: `create <device>` retains
  the goal/context and selected modalities, `observe` returns compact bounded
  projections (`state`, `semantics`, `logs` with `--package`, `property`,
  `console`/`network` with `--cdp`, `screenshot` with optional `--inline-image`),
  `follow` streams the selected live modalities and switches sources live when
  the selection changes through `observe`/`configure` (saving `ref` and bounds
  on semantic controls), `act` runs an ordered batch of coordinate-free actions
  under one lease using the current `expected_revision` (one flow run for local
  targets, with pause/steering still stopping before the next action), `run`
  delegates the session goal to a background bounded agent run that consumes
  steering between iterations, and `steer`, `pause`, `resume`, `take-over`,
  `release` and `cancel` let a person or coding agent intervene without losing
  context. Sessions persist across API restarts as `suspended` (resume
  explicitly), and a stale revision is refused with 409 `agent_session_stale`
  instead of executing.

### Live observation and benchmarks

- Switch observation modalities live with
  `device-control device follow <id> --modality state --modality semantics
  --modality logs --modality property --modality console --modality network`.
  Selected-but-unavailable modalities arrive as honest `gap` events.
- `device-control benchmark list` exposes the local playground and external
  suites plus measured configuration `recommendations`; `device-control
  benchmark playground --open` serves the synthetic games; `device-control
  benchmark experiment` screens configurations (`scripted-browser`,
  `ollama-browser` local model, `graph-browser` composed component graph for
  turn-based fixtures or frame pipelines with blob/gap/VLM perception (presence
  or refined point grounding) via Ollama or an OpenAI-compatible local
  `llama-server` (`--backend openai`; manage its lifecycle with
  `benchmark local-vlm start|status|stop` (detached supervisor owns the CUDA server and shared-capacity VRAM claim across API restarts)), target tracking/actuator prediction, OCR
  text actions or directional/range continuous key control,
  `external-command`, checked with `benchmark adapter-check` against the
  versioned describe/trial contract) with targets, budgets and successive
  halving; search spaces vary scalar options, nested graph paths and structural
  graph variants;
  `device-control benchmark optimize --space <file>` screens a declared
  controller or graph-component search space (nested `path` dimensions can
  vary graph node config, guards and topology); `device-control benchmark simulate --fixture
  <fixture>` runs declared policies or an action script closed-loop against
  deterministic fixture models (or `--trace <id>` to replay recorded state
  actions and report state agreement), and the `simulated-policy` controller
  runs the same models through `experiment`/`optimize` without a browser;
  `device-control benchmark route <benchmark>` chooses the best measured
  configuration under hard constraints, optional `--context key=value`
  evidence scoping and reports the gap to best; `device-control benchmark
  evaluate-router --task-set <id>` evaluates declared router policies
  (`global`, `context-exact`, `context-nearest`, `context-tree`,
  `context-linucb`, `rules`, `oracle`) on held-out tasks and reports the gap
  to the best known configuration;
  `device-control benchmark route-policy <benchmark> --policy <kind> --context
  key=value` applies a deployable policy to a new task context and returns a
  persisted `decision_id`; `device-control benchmark route-feedback --decision
  <id> --metric <value>` records the live outcome, updates reward/regret and
  learned models, and `benchmark router-state` reports adaptive state and
  recent regret drift. Bind a live flow or session run to a decision with
  `flow run --route-decision <id> [--route-metric <value>]` or
  `agent-session run <id> --route-decision <id> [--route-metric <value>]` to
  apply the selected `agent-session` runtime and capture its outcome
  automatically as `route_capture` (benchmark-only selected controllers fail
  closed with `route_runtime_not_applicable`; explicit runtime conflicts fail
  with `route_runtime_conflict`); or run the decision's own selected benchmark
  configuration with
  `benchmark route-run <decision-id> [--max-trials <n>] [--route-note <text>]`.
  `benchmark watch <id> [--after <sequence>]` follows live events or replays
  the persisted event ledger after a restart, and `benchmark compare <id>
  [--baseline <id>] [--tolerance-percent <n>]` reports per-arm metric, success,
  latency, throughput, cost and inference deltas with a regressed/improved/mixed
  verdict against an explicit baseline or the most recent older matching run;
  `benchmark export <id> [--out <file>] [--include-traces]` produces a
  checksummed portable experiment record with events, traces and routing
  lineage; `benchmark import <file>` validates and restores one without
  overwriting existing experiment ids.
  The catalog declares an available `architecture-resilience` suite
  (capability loss, interface disagreement, live steering, model switching,
  shared hardware pressure, human interference, delegation efficiency) run by
  the `architecture-harness` controller on the deterministic in-process
  `agentgraph` harness; live steering, human takeover, CPU pressure and
  direct/semantic delegation can instead run on real agent sessions with
  `transport=live-session` + `device=<id|serial|name>` for all seven scenarios
  including real observation-provider capability loss and observation-lag
  faults plus a live session runtime variant switch (evidence labelled
  `surface=live-session`, `engine=control-agent-session`). Use the
  live-session-only `session-action-throughput` benchmark
  (`action_kind`/`action_target`) to measure real actions/s on a device,
  browser target or desktop; live delegation supports direct, semantic,
  skill and agent levels (skill runs the declared `settle` catalog skill;
  agent runs a bounded live-graph agent loop with terminal verification);
  delegation tokens are explicitly modeled from parent round trips.
- Query the declared coordinate-free skill catalog with `skill list` /
  `skill get <id>` (or `GET /api/v1/skills`), project applicability for a live
  session with `agent-session skills <id>` (exact gaps before actuation), and
  run one with `agent-session skill <id> <skill> --arg key=value` (or
  `POST /api/v1/agent-sessions/{id}/skill`). Declared skills use typed
  parameters and templates and run through the ordinary session flow owner.
  Live device benchmarks (`family: device`, first entry
  `android-open-settings`) run through `agent-session` controllers on a
  reachable device matched by surface, reset home, verify one terminal
  assertion and derive metrics declared with `metric.source` such as
  `wall_ms`; route-bound flows/sessions auto-fill that metric from execution
  telemetry when `route.metric` is omitted. See
  Studio `/benchmarks` renders schema-generated controller option controls
  (enum/boolean/numeric/string/JSON with an advanced raw JSON fallback) and
  surfaces the live sandbox, router state, decisions,
  feedback, replays and simulations and can run a decision's selected
  configuration. See
  `docs/concepts/BENCHMARKS.md` for the catalog, graph/component vocabulary,
  controller options, model accounting, simulation/replay contract, Pareto
  frontier, recommendation aggregation, held-out task sets, contextual routing
  and reproducibility contract.

### Learning and program use

Use `device-control-usage` for comparable task evidence. Keep target, profile
and version contexts distinct; remembered selectors and endpoints require
current verification. The declared `device-control.volume`, `do-task`,
`author-flow` and `replay-flow` programs use automatic learning. Inspect their
outcome and delivery receipt; nested calls share the parent attempt. For manual
learning, use `prompt-manager skill read vrooli-memory`. Never record device or
browser contents, credentials or private URLs in memory.

Read `prompt-manager skill read program-runtime` when invocation or result
handling is unfamiliar. Recurring joins belong in programs; device identity,
leases, replay validation and recovery guarantees remain in the scenario.
