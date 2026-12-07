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

Seven explicit machines replace inference from logs:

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
because it is the harness's own statement of what happened. Each category carries a
remediation and a retry budget from the behavior model.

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

An operation is exactly the transitions its events cause. Validation fails if a
required state cannot take one of those events on the named machine, so the
control surface cannot drift from the machine. When an operation has more than
one outcome (`decide_permission`) the caller must choose an event; guessing is
refused. `harness plan` simulates a sequence from each machine's initial state
and stops at the first blocked step, which is how a caller verifies an operation
order before touching a live run.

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

## Admission and evidence

Evidence is a durable record per exact model identity:

```json
{
  "schema_version": "1",
  "suite_version": "v1",
  "models": {
    "gemma4:12b": {
      "harness": "opencode",
      "digest": "…",
      "observed_at": "2026-12-07T…Z",
      "probes": {
        "structured_call": {"pass": true},
        "argument_fidelity": {"pass": true},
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

```bash
resource-ollama models probe-tools --model <model> \
  --write-evidence "$HOME/.vrooli/state/harness/evidence.json"
resource-opencode harness admit --role code.local --model <model>
```

The probe suite is executed over the native tool-call path: exactly one
structured call, exact arguments, a constrained enum argument (the observed
production failure passed its own text-model id as an image model), use of the
tool result, honest reporting of a tool error, no silent retry, and no empty
turn. `resource-ollama models doctor` fails a tool role unless the suite passes.

## Pure topology and conformance

Every model in the OpenCode provider is selectable by the default coding agent,
so the provider contains only agent models: roles whose **required
capabilities** include `tools`. A model's own advertised capabilities are not
role authority; that confusion is how a chat model became an agent. Chat-only
models live behind `resource-ollama gateway chat`.

`config ensure` projects:

- the `ollama` provider from policy, filtered to admitted agent models;
- `default_agent: build` and a capable non-local default;
- a compact local agent only for an admitted local model, using the
  `local-compact` profile declared in the contract;
- no hand-written patch agent and no derived chat agent. Legacy agents with the
  projection marker are pruned.

```bash
resource-opencode harness conformance
```

Conformance fails on a hand-written `prompt`/`system`/`tools` agent (unless it
exactly matches a declared profile), an unadmitted local model in the active
model, the picker, or a tool-requiring policy role. It is the executable form of
"no patch topology".

## Where the pieces live

| Piece | Path |
|---|---|
| Contract data | `packages/cli-core/harnesscontract/contract.json` |
| Types, validation, trace, taxonomy, telemetry, admission, conformance | `packages/cli-core/harnesscontract/` |
| Probe suite executor | `resources/ollama/cli/internal/models/tool_suite.go` |
| Session telemetry reader | `resources/opencode/cli/internal/telemetry/` |
| Projection writer | `resources/opencode/cli/internal/config/` |
| Command surface | `resources/opencode/cli/internal/harnesscli/` |

## Verification

```bash
cd packages/cli-core && go test ./harnesscontract/
cd resources && go test ./ollama/cli/internal/models/ ./opencode/cli/...
resource-opencode harness validate
resource-opencode harness conformance
resource-opencode harness control --operation interrupt
resource-opencode harness plan --operations submit,message,interrupt
resource-opencode harness measure --since 7d
```

The tests assert the contract's graph invariants, the executor's probe ids match
the contract, the error fixture classifies as a denial, a chat role is never
projected as an agent even when its model declares `tools`, an unadmitted local
model never becomes the default or the compact agent, controls bind to real
transitions, and the live harness value vocabulary is fully mapped.

Verified 2026-12-07 on the live store: `harness validate` and
`harness conformance` pass with zero findings; `harness measure --since 30d`
covered 206 sessions, ~46k turns and 90 compactions with zero unmapped observed
values, 99.1% cache-read share, and a 14.3s average turn over 45,897 bounded
latency samples (148 outliers above five minutes). The only calibration errors are the measured
Granite empty-turn rate (8 of 101, 7.9%, after excluding errored turns that
previously looked empty) and the upstream compaction summary hitting its output
limit; both are reported as data, not hidden.
