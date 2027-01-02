# External benchmark adapters

Upstream suites (`OSWorld`, `WebArena`, `VisualWebArena`, `ScreenSpot`,
`BrowserGym`, `MiniWoB++`, `AndroidWorld`, `Gymnasium`) stay owned by their
projects. Device Control launches one operator-configured executable per trial
and speaks one versioned stdin/stdout JSON contract.

## Contract

Schema: `vrooli.device-control.benchmark-adapter/v1`

Request (one JSON object on stdin):

```json
{
  "schema": "vrooli.device-control.benchmark-adapter/v1",
  "operation": "trial",
  "experiment_id": "…",
  "benchmark_id": "miniwob",
  "task_id": "click-button",
  "task_set": "smoke",
  "benchmark": { "…": "catalog entry" },
  "controller": { "…": "controller spec with options" },
  "trial": 1,
  "seed": 7,
  "timeout_ms": 120000
}
```

`operation` is `trial` (execute one attempt) or `describe` (report setup
readiness and task inventory without spending a trial). When `task_id` is
empty the adapter chooses deterministically from `seed`.

Trial outcome (one JSON object on stdout, no trailing output):

```json
{
  "schema": "vrooli.device-control.benchmark-adapter/v1",
  "metric": 42.5,
  "metric_name": "success_rate",
  "success": true,
  "outcome": "passed",
  "task_id": "click-button",
  "reason": "",
  "details": {},
  "actions": 3,
  "observation_calls": 2,
  "inference_calls": 1,
  "input_tokens": 120,
  "output_tokens": 24,
  "cost_micros": 0
}
```

- `metric` must be finite; `metric_name` when present must match the catalog
  metric.
- `outcome` is optional (`passed`, `failed`, `error`, `invalid`) and must
  agree with `success`.
- `task_id` when present must match a requested `task_id`.
- Legacy adapters may omit `schema`, `outcome`, `task_id`, `metric_name` and
  token fields; the runner derives outcome from `success` and records wall
  time itself.
- A non-zero exit, invalid JSON, trailing output, oversized output (>1 MiB) or
  a timeout fails the trial honestly; cancellation terminates the process
  group.

Describe response:

```json
{
  "schema": "vrooli.device-control.benchmark-adapter/v1",
  "adapter": "miniwob",
  "version": "1.0.0",
  "ready": true,
  "tasks": ["click-button", "focus-text"],
  "capabilities": ["describe", "task-selection", "seeded"],
  "issues": [],
  "details": {}
}
```

`ready: false` with actionable `issues` is how an adapter reports missing
dependencies or configuration without failing the probe.

## Check an adapter

API and CLI both invoke `operation: describe`:

```sh
curl -sS -X POST http://localhost:16465/api/v1/benchmarks/miniwob/adapter-check \
  -H 'Content-Type: application/json' \
  -d '{"command":"/path/to/miniwob-adapter","args":["--suite","smoke"]}'

device-control benchmark adapter-check miniwob --command /path/to/miniwob-adapter
```

Controller options: `command`, `args`, `working_dir`, `env`, `task_id`,
`task_set`, `probe_timeout_ms` (100–120000, default 10000). The catalog entry
can declare `adapter_command` instead of passing `--command` each time.

## Reference adapter (conformance fixture)

`reference_adapter.py` implements the full contract locally with no upstream
dependencies. Use it to verify setup and probe/model wiring:

```sh
device-control benchmark adapter-check miniwob \
  --command python3 --arg adapters/reference_adapter.py
```

It implements `describe` and two tasks (`echo`, `echo-fail`); setting
`REFERENCE_ADAPTER_NOT_READY=1` makes `describe` report `ready: false` with an
issue. It is a contract fixture, not a benchmark score.
