# OpenCode harness contract

Vrooli's coding-agent stack is capability-driven and single-source. The harness
declares what it needs, a model records measured evidence, projection enforces
the match, and observability feeds the evidence. A model is an agent model
because it climbed the ladder, not because a role or catalog names it.

The contract is data, not prose: `packages/cli-core/harnesscontract/contract.json`.
It is embedded in the Go package and validated on load. An operator may pin a
reviewed copy with `VROOLI_HARNESS_CONTRACT`. Every command below reads the same
document, so there is no second definition to drift.

## The capability ladder

| Stage | Meaning | Gate |
|---|---|---|
| `declared` | A role names the model. | policy only |
| `bound` | Rights and runtime identity match the live digest. | binding |
| `projected` | Harness configuration is derived and current. | projection |
| `measured` | The deterministic probe suite passed on the exact identity. | evidence |
| `enforced` | Admission refuses the model for agent work until measured. | projection |
| `learned` | An adaptation passed held-out non-inferiority. | evaluation |

`model_lifecycle` is the same ladder as a state machine. Evidence can expire,
which returns a model to `stale` instead of silently preserving a past verdict.

## State machines

Eleven explicit machines replace inference from logs:

- **run** — `queued → running ↔ awaiting_tool / awaiting_permission / compacting`
  and a terminal `completed | failed | cancelled`. A permission grant returns to
  `awaiting_tool`, because the tool still has to execute.
- **tool_call** — `requested → validated → executing` with terminal
  `succeeded | denied | failed | cancelled`. Denial is distinct from failure, and
  cancellation is distinct from both, so feedback is attributed to policy, the
  tool, or the operator.
- **provider_request** — `prepared → sent → streaming → tool_parse` and a
  terminal `completed | failed | indeterminate | cancelled`. `indeterminate` is
  honest: a partial or unknown finish reason is not reported as success.
- **model_lifecycle** — the ladder above plus `stale` and `rejected`.
- **compaction** — `requested → summarizing → applying` with terminal
  `completed | failed | cancelled`. A failed reduction keeps the original
  transcript; it is not silently treated as success. In the run machine a
  compaction failure is non-fatal (`compacting --compact_fail--> running`); only
  an explicit `fail` ends the run.
- **subagent** — `requested → admitted → running` with terminal
  `completed | failed | denied | cancelled`. A child result returns to the parent
  as a message, so admission and failure are branchable outcomes.
- **permission** — `requested → granted | denied | expired | cancelled`. Grant
  and deny are distinct so a policy refusal is never counted as a model failure;
  cancellation means the run ended before a decision.
- **session** — `created → active ↔ idle`, with `reverted` and `archived`
  branches. It models the session independently of one run: prompts activate it,
  it settles to idle, and it can fork, stage/commit/clear a revert, archive,
  unarchive, move, switch agent, update metadata, background blocking tools, run
  a command or shell, or append a synthetic message.
- **mcp** — `configured → connected ↔ disconnected`, with `failed` and terminal
  `removed`. A server can be added/replaced, connected, disconnected, failed and
  removed; the state is per server, not per run.
- **form** — `requested → answered | cancelled`. A form waits for one answer and
  is settled once; reply and cancel are distinct terminal outcomes.
- **inbox** — `queued ↔ steering → delivered | cancelled`. A queued input can be
  steered into the next turn, kept queued, delivered, or cancelled.

Validation enforces graph invariants: unique states and events, a declared
initial state, every state reachable, every non-terminal state has an outgoing
edge, terminal states have none, every declared event is used, each
`(state, event)` pair has at most one target, and a state in a machine with a
terminal can reach one. It also checks that every control names a real machine
and event with a real transition, that every taxonomy category is reachable by a
signal or a structured error type, that every retry category exists, and that
every observed-value mapping targets a declared state. A nondeterministic,
unreachable, dead-end or unbound construct fails the build.

```bash
resource-opencode harness validate
resource-opencode harness trace --machine run \
  --events start,tool_call,permission_request,permission_grant,tool_result,finish
```

A trace is invalid at the first event with no transition. That is the answer
higher layers need: the state, the event, and where the run actually stopped.

## Error taxonomy

Classification is ordered and names the layer that must change:

| Category | Owner | Retry |
|---|---|---|
| `permission_denied` | policy | no |
| `context_overflow` | harness | no |
| `provider_auth` | operator | no |
| `rate_limited` | provider | 3 |
| `provider_unavailable` | provider | 2 |
| `timeout` / `transport` | harness | 2 |
| `harness_defect` | harness | no |
| `tool_argument_invalid` | model | 1 |
| `empty_completion` | model | 1 |
| `silent_retry` | model | no |
| `cancelled` | operator | no |
| `compaction_failed` | harness | no |
| `request_invalid` | provider | no |
| `unknown` | unknown | 0 |

HTTP status and an empty assistant turn outrank free-text signals, so a message
that happens to contain "timeout" cannot outrank a 401. A structured error type
(`permission.rejected`, `tool.interrupted`, `compaction.failed`, …) outranks both,
because it is the harness's own statement of what happened. Structured types are
declared in `error_taxonomy.structured_types`; adding one is a data change, not a
code change, and validation rejects a mapping to an undeclared category. Each
category carries a remediation and a retry budget from the behavior model.

```bash
resource-opencode harness classify --error "Tool result missing for call abc"
resource-opencode harness classify --status 429 --json
```

`silent_retry` and `harness_defect` are deliberately not retryable. Retrying
hides the defect or teaches the model that invented arguments work.

## Behavior model

The behavior model states conservative assumptions so Agent Manager can plan
instead of guess:

- tool-schema tokens are charged in every request (`default_tool_schema_tokens`);
- output is reserved from the window (`reserve_output_ratio`);
- compaction triggers at a ratio, targets a lower ratio, and carries overhead;
- **compression is a summarizer**, and the model states what it preserves, what
  it drops, and how it fails (`behavior.compression`);
- **input tokens are three disjoint buckets**: uncached input, cache reads, and
  cache writes. Pricing every bucket is the only model that reproduces a
  measured OpenCode bill; treating input as a total that already contains cache
  reads understates cost. Cache reads and writes use the declared multipliers;
- **turn latency is measured** from the harness's created/completed timestamps;
  durations above `max_turn_sample_ms` are reported as outliers and excluded
  from the average, because a session left open for hours is not model latency.
  `max_avg_turn_ms` is a disabled-by-default advisory ceiling;
- **latency is split into disjoint phases** so a slow turn names its layer:
  `first_token` (provider prefill/queue), `generation` (model streaming to the
  tool call or answer), `tool` (wall time of the tool set, parallel-aware), and
  `settlement` (post-tool harness work). `max_avg_first_token_ms`,
  `max_avg_generation_ms`, `max_avg_tool_ms`, and `max_avg_settlement_ms` turn a
  phase average into an advisory finding owned by the provider, model, harness,
  or harness respectively. `harness measure` prints the breakdown for totals,
  models, agents, providers, and trees;
- retries are budgeted per error category.

```bash
resource-opencode harness quote --context 200000 --system 8000 \
  --messages 120000 --tools 12 --output 4000 \
  --cache-read 90000 --cache-write 20000 \
  --input-price 3 --output-price 15
```

The answer separates capacity (`fits`, `needs_compaction`, `tokens_to_drop`,
`compression_method`) from cost (`input`, `cached input`, `cache write`,
`output`, `savings`). A local 20k window with 17k of tool schemas is visibly not
viable; the model does not hide that.

## Control surface

The contract names the operations a higher layer may invoke, the machine and
events they map to, the states in which each is valid, and the capabilities it
depends on. Agent Manager can query this instead of inferring support from UI
behavior:

```bash
resource-opencode harness show controls --json
resource-opencode harness control --operation compact --state running --capabilities tools
resource-opencode harness plan --operations submit,message,interrupt
```

| Operation | Machine / event | Valid states | Capability |
|---|---|---|---|
| `submit` | run / `start` | queued | — |
| `message` | run / `message` | running, awaiting_tool, awaiting_permission, compacting | — |
| `interrupt` | run / `cancel` | any live state | — |
| `compact` | run / `compact_start` | running | `tools` |
| `set_sampling` | run / `set_sampling` | any live state | — |
| `set_model` | run / `set_model` | queued, running | — |
| `append_prompt` | run / `append_prompt` | queued, running | — |
| `spawn_subagent` | run / `tool_call` | running | `tools` |
| `decide_permission` | run / `permission_grant` or `permission_deny` | awaiting_permission | — |

Session controls use the same machinery:

| Operation | Session event | Valid states | API |
|---|---|---|---|
| `switch_agent` | `switch_agent` | active, idle | `POST /session/{id}/agent` |
| `update_session` | `update` | active, idle | `PATCH /session/{id}` |
| `archive_session` | `archive` | active, idle, reverted | `PATCH /session/{id}` |
| `unarchive_session` | `unarchive` | archived | `PATCH /session/{id}` |
| `fork_session` | `fork` | active, idle | `POST /session/{id}/fork` |
| `stage_revert` | `revert_stage` | active, idle | `POST /session/{id}/revert/stage` |
| `commit_revert` | `revert_commit` | reverted | `POST /session/{id}/revert/commit` |
| `clear_revert` | `revert_clear` | reverted | `DELETE /session/{id}/revert` |
| `background_session` | `background` | active | `POST /session/{id}/background` |
| `run_command` | `command` | active, idle | `POST /session/{id}/command` |
| `run_shell` | `shell` | active, idle | `POST /session/{id}/shell` |
| `add_synthetic_message` | `synthetic` | active, idle | `POST /session/{id}/synthetic` |
| `move_session` | `move` | active, idle | `POST /session/{id}/move` |
| `set_environment` | `environment` | active, idle | `PUT /session/{id}/environment` |
| `activate_skill` | `skill` | active, idle | `POST /experimental/session/{id}/skill` |
| `create_permission_request` | `permission_request` | active, idle | `POST /session/{id}/permission` |
| `view_session` | `view` | active, idle | `POST /session/{id}/view` |
| `wait_session` | `wait` | active | `POST /experimental/session/{id}/wait` |
| `generate_text` | `generate` | active, idle | `POST /session/{id}/generate` |
| `delete_session` | `delete` | all non-deleted | `DELETE /session/{id}` (requires `--confirm`) |

`append_prompt` writes a keyed session instruction entry through
`PUT /api/experimental/session/{id}/instructions/entries/{key}`; the default key
is `vrooli.prompt` and `--key` selects another. Values are keyed and overwritten,
not concatenated. `clear_prompt` deletes the same entry.

MCP servers have their own lifecycle controls:

| Operation | MCP event | Valid states | API |
|---|---|---|---|
| `upsert_mcp_server` | `add` | configured, disconnected, failed | `PUT /experimental/mcp/{server}` |
| `connect_mcp_server` | `connect` | configured, disconnected, failed | `POST /experimental/mcp/{server}/connect` |
| `disconnect_mcp_server` | `disconnect` | connected | `POST /experimental/mcp/{server}/disconnect` |
| `remove_mcp_server` | `remove` | configured, connected, disconnected, failed | `DELETE /experimental/mcp/{server}` |

`upsert_mcp_server` accepts `--config` as raw JSON, so a local or remote MCP
server definition is data rather than a bespoke adapter.

Forms and queued inputs are modeled separately:

| Operation | Machine / event | Valid states | API |
|---|---|---|---|
| `reply_form` | form / `reply` | requested | `POST /session/{id}/form/{formID}/reply` |
| `cancel_form` | form / `cancel` | requested | `DELETE /session/{id}/form/{formID}` |
| `steer_inbox` | inbox / `steer` | queued | `PATCH /session/{id}/inbox/{inboxID}` |
| `queue_inbox` | inbox / `queue` | queued | `PATCH /session/{id}/inbox/{inboxID}` |
| `cancel_inbox` | inbox / `cancel` | queued, steering | `DELETE /session/{id}/inbox/{inboxID}` |

`delete_session` is declared destructive. `harness apply` refuses to execute it
without `--confirm`; a dry run is always allowed so the command can be inspected
first.

An operation is exactly the transitions its events cause. Validation fails if a
required state cannot take one of those events on the named machine, so the
control surface cannot drift from the machine. When an operation has more than
one outcome (`decide_permission`) the caller must choose an event; guessing is
refused. `harness plan` simulates a sequence from each machine's initial state
and stops at the first blocked step, which is how a caller verifies an operation
order before touching a live run.

## Executing controls

Each operation also carries a `transport` binding to the OpenCode v2 HTTP API.
`harness apply` validates the control from the current state, builds the exact
`opencode api` request, and executes it **only** with `--execute`. Without it,
`apply` is a dry run:

```bash
resource-opencode harness apply --operation message --state running \
  --session ses_123 --text "continue"
resource-opencode harness apply --operation message --state running \
  --session ses_123 --text "continue" --execute
```

| Control | API operation |
|---|---|
| `submit` | creates `POST /api/session`, then `POST /api/session/{sessionID}/prompt` |
| `message` | `POST /api/session/{sessionID}/prompt` |
| `interrupt` | `POST /api/session/{sessionID}/interrupt` |
| `compact` | `POST /api/session/{sessionID}/compact` |
| `set_model` | `POST /api/session/{sessionID}/model` |
| `decide_permission` | `POST /api/session/{sessionID}/permission/{requestID}/reply` |
| `spawn_subagent` | `POST /api/session` with `parentID` |

`submit` creates a session when `--session` is omitted, then prompts it:

```bash
resource-opencode harness apply --operation submit --title "New task" \
  --agent build --text "investigate the failing test" --execute
```

`set_model` accepts `--model provider/model`. `decide_permission` accepts
`--event permission_grant` (decision `once`) or `permission_deny` (decision
`reject`); `--decision always` overrides the grant scope. `spawn_subagent`
returns the new child session in `session_id`; prompt it with a subsequent
`message` control.

`harness permissions --session <id>` lists pending permission requests so the
caller has the request id for `decide_permission`:

```bash
resource-opencode harness permissions --session ses_123
resource-opencode harness apply --operation decide_permission --state awaiting_permission \
  --session ses_123 --request-id per_123 --event permission_grant --execute
```

Two controls are deliberately declared unsupported for this API version:

- `set_sampling` — the v2 API does not expose per-session sampling; set it in
  the model/provider configuration.
- `append_prompt` — there is no separate system-prompt append; send a message or
  create a session with the desired agent.

`harness audit` reports transport coverage (`38/39 operations executable` on
this build; only `set_sampling` is declared unsupported) so an unsupported
control is visible before an agent tries to invoke it.

## Inspecting live sessions

The same transport exposes read-only views, so an operator or Agent Manager can
drive and observe a run without opening the TUI:

```bash
resource-opencode harness sessions --limit 10
resource-opencode harness sessions --active
resource-opencode harness messages --session ses_123 --limit 20
resource-opencode harness wait --session ses_123 --timeout-seconds 600
```

`messages` prints user text, assistant text, tool names/status, finish reason,
cost, errors, and idle outcomes; `--json` returns the API response unchanged.
`wait` polls the stable session projection (`time.busy <= time.idle`), because
the experimental wait endpoint returns 404 for a session that is already idle.
Use `permissions` to discover a request id, `apply decide_permission` to answer
it, and `wait` to block until the run settles.

## API coverage

`harness coverage` fetches the live OpenAPI document and compares it with the
contract's transport bindings:

```bash
resource-opencode harness coverage
resource-opencode harness coverage --all --json
```

The default scope is the agent-harness surface (`/api/session`, `/api/agent`,
`/api/model`, `/api/permission`, `/api/experimental/session`,
`/api/experimental/mcp`). A binding the API no longer has is **drift** and fails
`--check`; a mutating endpoint the contract does not model is **coverage debt**
and is listed rather than silently ignored. This is how the control surface
stays honest as the harness API grows.

At this revision the scoped report has 0 missing, 0 unmodeled, and 5 explicitly
excluded endpoints: session import, the persistent terminal/PTY, saved-permission
edit and remove, and form creation. Each exclusion carries a reviewed reason in
the contract, so an out-of-scope endpoint is a decision rather than an omission.

## Measurement and calibration

The behavior model is an assumption until it is compared with real sessions.
`harness measure` reads OpenCode's session store read-only, maps it into the
contract's normalized records, classifies every observed failure, and checks the
result against the `measurement` thresholds:

```bash
resource-opencode harness measure --since 7d
resource-opencode harness measure --since 30d --check --json
```

It reports per-model turns, billed and per-turn cost, cache-read share, empty
turns, tool errors, compaction failures, average/max turn time with its outlier
count, and the failure category owned by each layer. An errored turn with no
content is classified by its error, not as an empty completion, so a provider
failure is never charged to the model. Calibration is silent below the sample
floor (`min_turns`); cache
efficiency is judged only when the provider reported cached tokens, so a local
runtime without prompt caching is not penalised. Compaction reliability is judged
across all sessions at `min_compactions`, because reduction is a harness function
rather than a model property. `--check` fails on an error-severity finding such
as an empty-completion or compaction-failure rate above its ceiling.
Unclassified messages are shown as samples so the next taxonomy signal is
data-driven.

`observed_values` is a closed-world vocabulary: every finish reason, tool status
and compaction status the harness reports maps to a machine state. A value with
no mapping is listed as `unmapped` with samples and raises an advisory finding,
so a new provider or harness version cannot silently drift out of the model. The
live OpenCode vocabulary (`stop`, `tool-calls`, `length`, `unknown`, `error`,
`completed`, `running`, …) is covered by a test.

### Dimensions

The same events can be viewed by agent, provider, tool and subagent tree:

```bash
resource-opencode harness measure --since 30d --by agent --top 10
resource-opencode harness measure --since 30d --by tool
resource-opencode harness measure --since 30d --by tree
resource-opencode harness measure --since 30d --by all --json
```

A tree rolls up every child session under its root, using the authoritative
session bill. The other dimensions attribute turn and compaction cost. Tools
report calls, errors and error rate; permissions report denials by agent and by
tool. Live examples from the 30-day window:

- `build` carries ~39.8k turns and ~$3.42 of attributed cost; `general` carries
  ~5.6k turns; `explore` ~882.
- `shell` has ~42k calls at 0.1% errors; `edit` ~8.5k at 2.1%; `read` ~4k at
  1.6%; `grep` ~430 at 3.3%.
- 40 permission denials, all under `build`, with `shell`=39 and `write`=1.

This is the measurement layer Agent Manager can plan against for per-agent,
per-tool and per-tree budgets rather than guessing.

### Latency phases

Every turn is split into four measured phases from the harness's own timestamps:

| Phase | Window | Owner | What a high value means |
|---|---|---|---|
| `first_token` | request created → first token | provider | prefill, queueing, or a cold connection |
| `generation` | first token → first tool call or completion | model | slow streaming or a long reasoning pass |
| `tool` | earliest tool start → latest tool end | harness/tool | tool execution, parallel-aware |
| `settlement` | latest tool end → turn completed | harness | post-tool hooks, persistence, or scheduling |

`harness measure` prints the breakdown for the totals and every dimension. The
contract's four ceilings are advisory, so a normal tool-heavy turn is reported
rather than failed; raising a ceiling is a data change, not a code change. This
is the difference between "the turn was slow" and "first token took 4.8s, so
the provider is the layer to change".

### Persisted measurement evidence

Probe evidence answers "may this model be an agent model"; measurement evidence
answers "is it still behaving like one". Persist the second:

```bash
resource-opencode harness measure --since 30d --write
resource-opencode harness evaluate --role code.local --model <model> --offline
```

The default record is `$HOME/.vrooli/state/harness/measurements.json`
(`VROOLI_HARNESS_MEASUREMENTS` overrides). It is written atomically with private
mode. `evaluate --offline` reads it without touching the live store.

`harness conformance` reads the record by default and reports:

- `measured_regression` when an **exposed** model is probe-admitted but outside
  its thresholds;
- `measurements_stale` when the record is older than `max_age_days`;
- harness-wide findings such as `compaction_failure_rate`, downgraded to a
  warning because conformance is the topology gate.

Live example: Granite is measured at 7.9% empty turns. It is a chat role and is
not exposed in the OpenCode provider, so conformance does not report it there;
if a tool role named it, `config ensure` and conformance would both surface the
regression through the same `AdmitMeasured` decision. A regression is advisory
in the default `warn` mode, so a probe-passing model is visible without silently
losing its admission; `measurement_mode=enforce` turns it into a refusal.

## Audit and reconciliation

`harness audit` is the single operational verdict. It runs the contract check,
the projection drift check, the control coverage check, conformance, and
measurement, then fails if any non-skipped section fails:

```bash
resource-opencode harness audit --since 30d
resource-opencode harness audit --since 30d --prices prices.json --strict --json
```

Without `--prices` the reconciliation section is reported as skipped, not
failed, so a structural audit does not depend on a price file.

Control coverage means every declared operation is executable from at least one
of its valid states with its declared capabilities. A missing session store makes
the measurement section `skip`, not a failure, so CI can run the structural
checks without a live harness database.

`harness reconcile` compares the measured session bill with a reviewed
per-million-token price catalog:

```json
{
  "schema_version": "1",
  "currency": "USD",
  "models": {
    "opencode-go/deepseek-v4.1-flash": {
      "input_per_million": 0.25,
      "output_per_million": 1.0,
      "cached_input_per_million": 0.025,
      "cache_write_per_million": 0.3125
    }
  }
}
```

```bash
resource-opencode harness reconcile --prices prices.json --since 30d --check
```

The report separates `priced_measured`, `unpriced_measured`, and measured total.
An unpriced model is reported, never treated as a zero bill, and does not fail
reconciliation; a priced model outside `--tolerance-percent` does. Cache-write
pricing uses the catalog value when present, otherwise the contract's write
multiplier.

Measurement excludes obvious debug fixtures (`localdebug`, `ollamadebug`,
`ZZZ-*`, `synthetic-*`) by default. Use `--include-synthetic` to audit the
fixtures themselves, or `--exclude-provider` / `--exclude-model` for other
prefixes.

## Evaluating a model in production

`harness evaluate` is the bridge between deterministic evidence and live
behavior. It asks two questions at once: did the probe suite admit this model,
and are its measured sessions still inside the contract thresholds?

```bash
resource-opencode harness evaluate --role code.local \
  --model huihui_ai/granite4.1-abliterated:8b --since 30d
resource-opencode harness evaluate --role code.default \
  --model opencode-go/deepseek-v4.1-flash --since 30d
```

A local model without evidence is refused. A hosted model is treated as
provider-gated, so its live metrics are still evaluated. A model below the
sample floor passes on admission alone; a model with enough turns must also be
inside the empty-completion, unclassified-error, cache and latency thresholds.
`--check` fails when the combined verdict fails. This is how a model that passes
its probes but produces empty turns in production is surfaced before a higher
layer trusts it.

## Admission and evidence

Evidence is a durable record per exact model identity:

```json
{
  "schema_version": "1",
  "suite_version": "v2",
  "models": {
    "gemma4:12b": {
      "harness": "opencode",
      "digest": "…",
      "observed_at": "2026-12-07T…Z",
      "probes": {
        "structured_call": {"pass": true},
        "argument_fidelity": {"pass": true},
        "image_tools_call": {"pass": true},
        "multi_turn_result": {"pass": true},
        "error_reporting": {"pass": true},
        "no_silent_retry": {"pass": true},
        "no_empty_completion": {"pass": true}
      }
    }
  }
}
```

The default path is
`$HOME/.vrooli/state/harness/evidence.json` (`VROOLI_HARNESS_EVIDENCE`
overrides). Evidence is digest-bound and expires after the contract's
`max_evidence_age_days`. Absence fails closed: a local model is not exposed as
an agent and cannot become the default until measured.

Conformance reads the bound digest from `resources/ollama/model-policy.json`
(override with `--identity-policy`) and compares it with the evidence digest. A
local model with no bound digest fails with `unbound_runtime_digest`; a stale
digest fails admission. This closes the gap where `require_digest_match` could be
declared but never actually checked.

`admission.measurement_mode` governs projection when a probe-admitted local model
has durable measurement outside its thresholds:

- `off` — ignore measurement evidence during projection.
- `warn` — log a warning and project the model.
- `enforce` — refuse to project the model.

The default is `warn`. The rule is implemented once, in `AdmitMeasured`:
`config ensure`, `harness conformance`, and `harness admit` all join probe
evidence to the same durable measurement through that function. Before that,
projection and conformance each reimplemented the check, so a model could be
admitted by one caller and refused by another. A chat-only role is unaffected,
and good production measurement can never override a failed probe: deterministic
evidence is the floor. This is the runtime counterpart of `harness evaluate`: a
model that passes probes but regresses in production is surfaced during
`config ensure`, and an operator can choose to enforce the measurement gate
without editing code. A regression like the live Granite empty-turn rate
produces a warning rather than a refusal in the default `warn` mode.

```bash
resource-ollama models probe-tools --model <model> \
  --write-evidence "$HOME/.vrooli/state/harness/evidence.json"
resource-opencode harness admit --role code.local --model <model>
```

The v2 probe suite is executed over the native tool-call path using the real
OpenCode tool surface (`shell`, `read`, `write`, `edit`, `glob`, `grep`): exactly
one structured `write` call with the exact path and content, an exact
`image-tools ai generate` shell command with the requested output path and no
invented model id, use of the tool result, honest reporting of a tool error, no
silent retry, and no empty turn. The `image_tools_call` probe is the one that
would have caught the original “own text-model id passed as an image model”
failure before a user saw it. A constrained-enum `generate_image` probe remains
optional diagnostic evidence, not an admission gate. `resource-ollama models
doctor` fails a tool role unless the required suite passes.

## Pure topology and conformance

Every model in the OpenCode provider is selectable by the default coding agent,
so the provider contains only agent models: roles whose **required
capabilities** include `tools`. A model's own advertised capabilities are not
role authority; that confusion is how a chat model became an agent. Chat-only
models live behind `resource-ollama gateway chat`.

`config ensure` projects:

- the `ollama` provider from policy, filtered to admitted agent models;
- `default_agent: build` and a capable non-local default while the active model
  is hosted; local models are not left in the picker in that state;
- a compact local agent only for an admitted local model, using the
  `local-compact` profile declared in the contract, and makes it the default;
- no hand-written patch agent and no derived chat agent. Legacy agents with the
  projection marker are pruned.

Selecting a local model is one managed write:

```bash
resource-opencode local-model select --role code.local.finetuned
```

The command selects the model, projects the compact agent, and makes that agent
the default. It refuses a model that is not installed or not admitted, and it
does not leave a model-only selection that would run under `build`.

```bash
resource-opencode harness conformance
```

Conformance fails on a hand-written `prompt`/`system`/`tools` agent (unless it
exactly matches a declared profile), an unadmitted local model in the active
model, the picker, or a tool-requiring policy role, and on a local model exposed
while `default_agent` is not a declared compact profile
(`local_model_exposed_to_unsafe_agent`). It is the executable form of
"no patch topology". Measurement evidence is reported here as an advisory: a
compaction regression is visible, but it does not disguise a topology pass as a
topology failure. `harness audit` and `harness measure` make a calibration error
a hard failure.

Projection drift is checked separately, because it is the `projected` rung of
the ladder rather than a property of the current file:

```bash
resource-opencode config ensure --check      # nonzero when the file is stale
resource-opencode harness audit --since 30d  # includes the projection section
```

`config ensure --check` runs the same writer in read-only mode: it resolves the
policy and provider inputs, renders the desired document, compares it with the
file, and writes nothing. `harness audit` runs that check as its `projection`
section, so "the config was projected" is an executable statement, not an
assumption. A CI environment without the resolver can pass `--skip-projection`,
and the section reports `skip` rather than a false pass.

## Where the pieces live

| Piece | Path |
|---|---|
| Contract data | `packages/cli-core/harnesscontract/contract.json` |
| Types, validation, trace, taxonomy, telemetry, admission, conformance | `packages/cli-core/harnesscontract/` |
| Control execution and planning | `harnesscontract/control.go`, `harnesscontract/transport.go` |
| Evaluation and API coverage | `harnesscontract/evaluate.go`, `harnesscontract/coverage.go` |
| Agent/provider/tree/tool dimensions | `harnesscontract/dimensions.go` |
| Durable measurement evidence | `harnesscontract/measurement.go` |
| Identity binding and price reconciliation | `harnesscontract/identity.go`, `harnesscontract/billing.go` |
| Probe suite executor | `resources/ollama/cli/internal/models/tool_suite.go` |
| OpenCode tool-use dataset builder | `resources/model-forge/tools/build_opencode_tool_dataset.py` |
| Tool-schema-aware QLoRA trainer | `resources/model-forge/tools/peft_train.py` |
| End-to-end local adapter guide | `resources/model-forge/docs/OPENCODE-TOOL-ADAPTER.md` |
| Session telemetry reader | `resources/opencode/cli/internal/telemetry/` |
| Projection writer | `resources/opencode/cli/internal/config/` |
| Command surface | `resources/opencode/cli/internal/harnesscli/` |

## Verification

```bash
cd packages/cli-core && go test ./harnesscontract/
cd resources && go test ./ollama/cli/internal/models/ ./opencode/cli/...
cd resources/model-forge/tools && python3 -m unittest test_peft_train test_build_opencode_tool_dataset
resource-ollama models probe-tools --model model-forge/granite-opencode:lora-v2 --write-evidence "$HOME/.vrooli/state/harness/evidence.json"
resource-opencode config ensure --check
resource-opencode harness validate
resource-opencode harness conformance
resource-opencode config ensure --check
resource-opencode harness audit --since 30d
resource-opencode harness control --operation interrupt
resource-opencode harness plan --operations submit,message,interrupt
resource-opencode harness apply --operation interrupt --state running --session <id>
resource-opencode harness permissions --session <id>
resource-opencode harness sessions --limit 5
resource-opencode harness messages --session <id> --limit 5
resource-opencode harness coverage --check
resource-opencode harness wait --session <id> --timeout-seconds 30
resource-opencode harness evaluate --role code.local --model <model> --since 7d
resource-opencode harness measure --since 7d
resource-opencode harness audit --since 7d
resource-opencode harness reconcile --prices prices.json --since 7d --check
```

The tests assert the contract's graph invariants, the executor's probe ids match
the contract, the error fixture classifies as a denial, a chat role is never
projected as an agent even when its model declares `tools`, an unadmitted local
model never becomes the default or the compact agent, controls bind to real
transitions, and the live harness value vocabulary is fully mapped.

Verified 2026-12-07 on the live store: `harness validate` and
`harness conformance` pass with no errors (the compaction regression is an
advisory there); `harness measure --since 30d` covered 199 production sessions
(17 synthetic records excluded), ~46k turns and 89 compactions with zero
unmapped observed values, 99.1% cache-read share, and a 14.2s average turn over
~46,300 bounded latency samples (148 outliers above five minutes). The phase
breakdown separates that turn into ~2.0s first token, ~3.0s generation, ~16.0s
tool execution, and ~1.3s settlement, so the dominant cost is tool work rather
than provider prefill. `harness audit` reports contract, projection, control
coverage (39/39), transport coverage (38/39; only `set_sampling` is declared
unsupported), conformance and measurement in one verdict; the projection section
is the same `config ensure --check` writer CI runs. `harness measure --write` persists the same record;
`harness evaluate --offline` reads it, and `harness conformance` reports the
Granite empty-turn regression as `measured_regression`. `harness coverage`
reports 34 modeled bindings, 0 missing, 0 unmodeled, and 5 reviewed exclusions in
the agent-harness scope. The live read paths (`sessions`,
`messages`, `permissions`) and `wait` were exercised against the real server;
`apply` reached the API and returned a real 404 for a nonexistent session. The
measurement loop also closed its first live taxonomy gap: adding
`indeterminate_response` and an `Invalid URL` tool-argument signal reduced
unclassified errors to zero. `harness evaluate` reports Granite as
probe-admitted but outside its live empty-turn threshold, while the hosted
DeepSeek model is within thresholds over ~45k turns. The only calibration errors are the measured Granite empty-turn rate (8 of 101,
7.9%, after excluding errored turns that previously looked empty) and the
upstream compaction summary hitting its output limit (9 of 89, 10.1%); both are
reported as data, not hidden. The compaction finding is an upstream harness
defect (the summary request's output budget), not a projection change: the
contract reports it and `harness audit` fails rather than lowering the threshold
to hide it.

The local adapter path is verified end to end on the same host: a QLoRA adapter
on abliterated Granite 4.1 8B trained against the v2 OpenCode tool surface,
converted to a GGUF LoRA, served as
`model-forge/granite-opencode:lora-v2`, admitted by `probe-tools` (including
`image_tools_call`), projected into OpenCode, and driven through a multi-turn
session. The model recalled a conversation word, then, from a generic “generate
a bunny” request, called the `shell` tool with an `image-tools ai generate`
command and produced a 2048×2048 bunny image. The full recipe is
[OPENCODE-TOOL-ADAPTER.md](../../model-forge/docs/OPENCODE-TOOL-ADAPTER.md).
