# Observing Tarazed

Start with the same owner and installation that submitted the work. A home CLI, a shared service identity and another signed-in person may see different records.

## Health

The [health handler](../../api/handlers/health/handler.go) serves `GET /health` and `GET /api/v1/health`. Its database ping is critical. A failed ping reports `unhealthy` and HTTP 503. The optional `model_runtime` check can report degraded health with HTTP 200 when enabled models cannot run. Read the body before diagnosing an individual model.

```sh
make status
make logs
image-tools status --json
image-tools models doctor --json
image-tools backends doctor
```

The first two commands run from `scenarios/image-tools`. For a Vrooli installation, `vrooli host inventory --json` describes the observed host. **This computer** shows active work, storage, the protected disk reserve and available memory. An absent hardware measurement leaves capacity unknown.

## Follow one job

Open **Activity** or read the job using the [CLI](../reference/cli-commands.md).

```sh
image-tools jobs list --limit 20
image-tools jobs get JOB_ID
image-tools jobs watch JOB_ID
```

| Observation | Interpretation |
|---|---|
| Queued with `start_after` | `paused` requires Resume. A time defers admission. Tonight targets the next 23:00 on the server. |
| Queued or admitting without progress | Read the scheduling queue and message for resource contention, model acquisition or checker preparation. Local analysis competes with local image work. A queue alone cannot identify a GPU bottleneck. |
| Running | Capture the operation, selected model, backend, hardware tier and progress. Compare the same workload on the same device. |
| Failed or cancelled | Inspect `failure_kind` and any safety or Gateway evidence. A missing cost is unknown. See [error handling](../internal/ERROR-HANDLING.md). |
| Succeeded but unavailable | Check owner, Guest view, retention and the current release decision. A historical job can outlive its managed file. |

A wait can end during drain before work finishes. Reopen the same ID after [restart](RUNBOOK.md#restarting-with-jobs-in-flight).

## Measurements

```sh
image-tools measures models --json
image-tools measures usage --json
image-tools models storage --json
image-tools safety feedback-stats
```

The [measures commands](../../cli/domains/measures/register.go) report recorded performance profiles and successful model use. Inspect sample count, device, profile, latency percentiles, peak memory and recording time together. Missing history cannot establish that a model is unused.

`model_evidence` holds owner-scoped runs, measurements, ratings and comparisons. `GET /api/v1/evidence/{operation}` explains the proposed model and wait, including setup bytes. The estimate uses recent successful runs on that hardware tier. See [model selection](../reference/house.md#what-changes-the-next-choice) and [performance checks](../internal/PERFORMANCE.md). A safety feedback rate describes labeled findings only.

## Logs and retention

Use lifecycle logs to correlate startup, dependency and admission failures with the job time. Check for `output retention disabled`, broker errors and incomplete model adoption. The retention cycle writes `retention/job-outputs-cycle.json` with protected counts and enforcement results. Inspect storage inventory before considering cleanup.

Keep diagnostic exports private. Job references, prompts, error text, file paths and review notes can identify people. Share a redacted extract with the version, time and observed failure. A healthy service does not certify release permissions, billing reconciliation or the integrity of a backup.
