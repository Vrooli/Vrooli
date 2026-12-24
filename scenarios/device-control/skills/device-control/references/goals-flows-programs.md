# Goals, flows, programs and learning

Read this when a task is more than one known call, when choosing how much
inference to spend, or when an exploration should become reusable.

## Cheapest route wins

Before spending inference, ask whether a goal has a free deterministic route:

```bash
device-control device plan "<name>" --goal "<goal>" --json
```

`device plan` reports the first deterministic route the agent would take: a
typed direct launch/key/settings route, a declared media/key step, or (with
`--probe`, one bounded semantic read) a unique semantic-label target. It reports
a `free` cost class and the `tokens` fallback; when nothing matches it names the
observation needed.

```bash
device-control device run "<name>" --goal "<goal>" --json
```

`device run` resolves the same plan and, when a deterministic route exists,
executes it as one step through the flow owner — no inference — under the same
lease, readback and honest verification as every operation. `--dry-run`
resolves and validates without actuation. A goal with no deterministic route is
reported instead of guessed.

The bounded agent takes the same route in the same order before observing or
inferring, so plan and agent cannot diverge. The agent and plan both read one
selector; the plan never promises a route the transport cannot dispatch.

## Bounded AI control

When no reusable flow exists and bounded AI control is appropriate, use
`device-control.do-task` with `goal`, exact `device`, `actor`, and exactly one
of `expect_selected`, `expect_foreground_package`, or `expect_screen_state`.
This governed path defaults to local inference and limits runs to 8 iterations
and 90 seconds; lower `max_iterations` or `max_duration_ms` when appropriate.

Observation and planning options:

- `observation_preference`: `semantic-first` (default, image fallback),
  `image-first` (semantic fallback), `semantic-only`, `image-only`.
- `planning_mode`: `automatic`, `direct`, or `decide_accurate_controller`
  (requires the local `decide.accurate` controller).

For direct remote `device-control agent start`, the operator selects the source
and supplies `VROOLI_AI_AUTH_TOKEN` plus matching `VROOLI_AI_CONSENT_GRANT`.
Direct `own-key` uses the configured Gateway provider key; per-user connected
accounts resolve only on an admitted Agent Manager run. Agent Manager run-bound
calls use the approved source, provider account, role and spend policy plus
Program Runtime operation proof; do not pass bearer tokens or consent receipts
as program inputs. Vrooli-credit calls require Device Control's LPBS caller
principal; run-bound credit calls additionally require Gateway's LPBS assertion
issuer.

## Flows and reusable work

| Situation | Step |
|---|---|
| Need one device task with identity resolution and outcome capture | `device-control.do-task` with device, `context_key`, actor and selected flow/revision or candidate |
| Need the intended device and reusable task flows | `device-control.prepare-task` with exact device ID or unique name and `context_key` |
| Have an authorized saved flow and exact revision | `device-control.replay-flow` with `device_id`, `context_key`, `flow_id`, `version`, actor |
| Inspect a candidate before reuse | `device-control flow get` with id and version; verify goal, device, context, preconditions and assertions |
| Have a new typed flow with an outcome assertion | `device-control.author-flow` with flow, `device_id`, `context_key`, actor |
| Have a repair candidate for a failed saved flow | `device-control.author-flow` with same inputs plus `flow_id` and `expected_version` |
| Need the promoted candidate definition | `device-control flow export <run-id>`; export alone does not save or validate a revision |
| Successful exploration should become reusable | Promotion requires independently verified goal completion and a terminal outcome assertion; if unavailable, author and validate a flow with an explicit assertion. Never treat a model's success claim as proof. |

A `context_key` names the task, app/profile and relevant versions. Reuse the
same key across attempts under comparable conditions; change it when assumptions
change. The library retains immutable revisions across restarts. Repairs
preserve assertions, authentication, redaction and transport policy and reject
stale versions. A terminal outcome assertion is required for promotion. Retain
unsupported or unavailable observation as an explicit verification gap.

Programs (`program-runtime`) call the scenario's lease-owned execution:

| Need | Program / call |
|---|---|
| Device capability plane in one bounded envelope | `device-control.capabilities` |
| Cheapest deterministic route from a program | `device-control.run-goal` (uses `device plan` / `device run` bindings; never spends inference) |
| Volume change with lease, recovery and verification | `device-control.volume` (relative/absolute goals, `confirm=true` for governed write, never sent to device) |
| Browser + device task with independent assertions | `program-runtime.cross-surface-task` |

Read `prompt-manager skill read program-runtime` when invocation or result
handling is unfamiliar. The selected program contract owns inputs and statuses.
Use Memory's receipt recovery for pending capture; repeating a domain operation
does not repair capture.

## Verification, authority and troubleshooting

Never drive raw ADB or remote control protocols, manufacture a lease, expose
renderer control, or place secrets in flows or memory. Credentials remain owned
by the credential authority. Never label a dry-run as successful actuation. A
fast command acknowledgement does not prove the requested screen or media state;
agent run evidence reports elapsed duration, planner calls, executed action
attempts/completions, and Gateway provider/model usage when available. Compare
token and USD micro-cost fields with their provenance; absent usage is unknown,
not zero. These measures support comparisons but do not establish task success
without an independent terminal assertion.

| Result | Next action |
|---|---|
| `device_selection_required` | Select exact ID or resolve ambiguous naming with the operator |
| `capability_gap` | Follow the owner's missing capability and next action; no actuation occurred |
| `identity_mismatch` | Stop using the selected flow; verify device and comparison context |
| `flow_failed` | Retain run evidence and failed step; create one repair candidate |
| flow version conflict | Re-read current revision before changing the candidate |
| promotion refused | Preserve the refusal; add real outcome proof or deterministic targeting and replay |
| `scenario_unreachable` | Read lifecycle status; retain the unknown observation |
| `no_grant` / `not_run_eligible` | Use the exact runtime grant path under existing task authority |
| No improvement across uses | Read setpoint-read and compare equivalent learning windows |

## Learning

Use `device-control-usage` for comparable task evidence. Keep target, profile
and relevant version contexts distinct; remembered selectors and endpoints
require current verification. The declared `device-control.volume`, `do-task`,
`author-flow` and `replay-flow` programs use automatic learning. Inspect their
outcome and delivery receipt; nested calls share the parent attempt. For direct
operations without automatic learning, use the manual path in
`prompt-manager skill read vrooli-memory`. Never record device or browser
contents, credentials or private URLs in memory.
