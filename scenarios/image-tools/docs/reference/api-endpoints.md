# API Endpoints — Image Tools

Human-readable reference for the API. The machine-readable
source of truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) —
doc generators, Postman collection builders, and SDK stubs read it
directly. The CI gate fails if the JSON drifts from the registered
handlers or from the CLI commands it claims to mirror.

Unary Connect requests use the contracts under
`packages/proto/schemas/image-tools/v1`. Multipart tool uploads, typed
settings, and saved steps are described by the owning handlers and the
[tool manifest](../internal/CAPABILITY-MANIFEST.md).

Connect-RPC errors use Connect's canonical error envelope and code set.
REST exceptions, such as multipart uploads, use the shared error
envelope (`packages/proto/schemas/image-tools/v1/shared/errors.proto`):

```json
{ "code": "<canonical_code>", "message": "<human readable>", "details": [...] }
```

## Access and Guest view

| Call | Action |
|---|---|
| `GET /api/v1/access` | Read access state before fetching personal data. |
| `POST /api/v1/access/guest` | The owner enters or leaves Guest view using a temporary code. |

Both return a JSON object with `mode` and `guest`. The mode is one of
`personal_local`, `local_multi_user` and `remote_vrooli`. The request body
for the second call contains `guest` as a boolean and `code` as a string
of 6 to 12 digits. Set `guest` to `true` to enter. Use `false` and the
same code to exit. Guest view restricts the entire owner across devices.

| Status | Code | Meaning |
|---|---|---|
| 400 | `invalid_request` | Supply the requested state and a valid code. |
| 401 | `unauthenticated` | Open the shared app with a verified session. |
| 403 | `forbidden` | The caller lacks access or the supplied code did not match. |
| 409 | `conflict` | The requested Guest state is already active. Refresh the access state. |
| 429 | `rate_limited` | Wait the number of seconds in `Retry-After`. |
| 503 | `unavailable` | The API could not verify or save the state. |

For listener addresses, service identities and reproducible checks, see the
[access configuration](configuration.md#home-shared-installations-and-guest-view).

## Owner controls and online spending

Read `GET /api/v1/safety/settings` before editing. Keep the returned ETag with the settings and send it in `If-Match` on `PUT /api/v1/safety/settings`. The write replaces the whole document. A successful response includes the current document and ETag. On HTTP 412, read the current version, compare it with the pending edit and let the owner choose before writing again. Older callers that omit the header still perform an unconditional replacement.

`GET /api/v1/ai/spending` returns an uncached owner summary. `recorded_usd` includes reported costs for failed attempts as well as completed work. `pending_usd` reserves estimates for unfinished online work. `resets_at` is the next UTC month boundary. `daily_limit_usd` and `default_job_limit_usd` are service limits. This call never returns another owner's amounts. A missing or incomplete ledger returns HTTP 503. Do not present it as zero.

For an AI submission, `model_missing` (409) directs the caller to model setup. `spend_limit` (402) asks the owner to review a cap or choose a local tool. The equivalent Connect error carries the reason in `Image-Tools-Error`. A desktop `household_license_required` decision applies only to the licensed feature. [License recovery](license.md) and [provider routing](configuration.md) use separate authorities.

## Discover and run a tool

| Call | Result |
| --- | --- |
| `GET /api/v1/tools` | Studio cards, groups, controls, ports and retirement reasons |
| `POST /vrooli.image_tools.v1.catalog.CatalogService/GetOperationCatalog` | Shared operations, optionally filtered by family |
| `POST /vrooli.image_tools.v1.catalog.ToolService/RunTool` | A pixel result, an accepted job, structured analysis or a saved run |
| `POST /vrooli.image_tools.v1.catalog.ToolService/GetToolRun` | The current stage, status and result of a saved run |

Read `paramsSchemaJson` from the operation catalog for each tool's settings.
`RunTool` accepts a JSON object containing the tool identifier, the caller's
managed references keyed by port, and flat settings. For example, a resize
request can use the following body.

```json
{
  "operation": "resize",
  "inputs": {"image": "input/swatch.png"},
  "settings": {"width": 480, "height": 320, "fit": "stretch"}
}
```

Use a reference belonging to the current caller. A text input such as
`prompt` belongs in `settings`. For layered scenes supply `plate0`,
`plate1` and so on in sequence. Send lists such as `timestamps_ms` as
arrays. Model-backed image operations accept an optional typed `ai` object.
Use a UUID for `operationId`. Keep the same inputs and settings when retrying
a submission. For a single job, follow the job ID through JobsService.

A book art preset that finishes a print through several steps returns
`steps.id` and `steps.revision`. Pass `{"id":"RUN_ID"}` to `GetToolRun` as the
same caller. The response reports the current stage, step count, status
and either a final managed reference or a failure message when finished.
The print width and height in inches apply to the final step.

Program Runtime exposes `image-tools/tools/list`, `image-tools/tools/run`
and `image-tools/tools/get`.
See the [CLI examples](cli-commands.md#run-a-tool-on-a-managed-file) and
[complete tool list](tools.md).

### Wait for an image report

Analysis tools return the report directly by default. To watch a longer check,
send the HTTP header `Prefer: respond-async` with `RunTool`. Check for
`Preference-Applied: respond-async` and read `analysis.jobId`. Multipart
clients can send the same preference to `POST /api/v1/analysis/{operation}`
with either a `file` or an `input_ref`. The multipart response has HTTP status
202 and carries `job_id` and the header `X-Image-Tools-Job-ID`.

Call `WatchJob` with this ID for capacity, progress and completion messages.
Reconnect using `GetJob` or wait once with `WaitJob`. On success, fetch
`GET /api/v1/blobs/{resultRef}` as the same owner. The response is an
`AnalyzeResponse` JSON document with `jobId` and one of `probe`, `quality`,
`duplicate`, `ocr`, `nsfw` or `faceDetection`. Save it if it must outlive
the output retention period. Canceled and failed jobs have no report.

Retry the submission with the same `operationId` (multipart `Idempotency-Key`),
operation and picture to recover the same job. Reusing the ID for a different
request returns `failed_precondition` on Connect or HTTP 409 on multipart.
A disconnected client leaves the job running. To stop work use `CancelJob`.

## System

### `GET /health`

Service health check. Returns API readiness plus dependency status.
Also mounted at `/api/v1/health` for client callers.
This is an operational REST exception by design: lifecycle systems,
load balancers, and curl probes must be able to read it without a Connect
client.

| | |
|---|---|
| **Auth** | None |
| **Response** | `Response { status: string, readiness: bool, service: string, timestamp: string, version: string, uptime_seconds: int64, dependencies: map<string, DependencyStatus> }` |
| **Errors** | None — always returns 200 with `status: "unhealthy"` if a dependency fails |
| **CLI** | `image-tools status` |

```bash
curl "http://localhost:${API_PORT}/health"
```

The proto type lives at `packages/proto/schemas/image-tools/v1/health/health.proto`
and mirrors `api-core/health.Response` field-for-field.

## Owner cleanup (controller-only)

Image-tools owns deletion of derived job outputs. Storage-manager may call the
shared owner contract below with `X-Vrooli-Recovery-Only: true`; apply also
requires `X-Vrooli-Recovery-Lock: held-by-storage-manager` and a fresh reviewed
preview. The provider is disabled by default and uses a seven-day minimum age.
Only successful terminal jobs whose result reference is an `out/` managed blob
are eligible. Model weights, adapters, inputs, conditioning assets, and local
absolute output paths are never eligible.

### `GET /api/v1/cleanup/estimate`

Returns bounded candidate count and bytes. Query parameters are
`min_age_seconds`, `keep_count`, and `max_bytes`.

### `POST /api/v1/cleanup/preview`

Recomputes the candidate list from an estimate. The body is
`{"estimate": { ... }}`.

### `POST /api/v1/cleanup/apply`

Deletes only IDs and blob keys carried by the reviewed preview. The body
contains `provider_id`, `preview`, `idempotency_key`, and `approval_mode`.
Repeated idempotency keys return the original result.

---

## Jobs (durable async lifecycle)

The `jobs` domain is the read + control surface over the server-owned
durable job system (`api/internal/jobs`). Jobs survive client
disconnects: a submit returns a job id + ETA immediately, work runs under
a server-lifetime context, callers block ONCE on `WaitJob` (never poll),
and progress streams over `WatchJob`. `Job.scheduling_queue` reports queue
policy: local work reports `CAPACITY`, and remote work reports `NETWORK_POOL`.
The single scheduler orders interactive, service and batch jobs, ages waiting
jobs, and obtains resource leases before execution. It does not
identify the execution device; `Job.lane` is a deprecated compatibility field.
Jobs move through queued, admitting, running and a terminal state. Active
cancellation reports canceling until worker cleanup and lease release finish.
A temporary admission refusal returns the job to queued without executing it.
A refused job carries `result_meta.capacity_wait=true` across admission
rechecks. Its message describes the last measured shortfall until preparation
advances. If the broker asks an idle service to release memory, the job reports
that request while waiting for the service. A failed handoff sets
`result_meta.capacity_reclaim_failed=true`. Further attempts by that job use
free GPU capacity without requesting another service restart. A run that lost
its resources during execution records `capacity_retries` separately.
`can_pause` indicates that
the scheduler can currently pause this job. A paused job has
`result_meta.start_after=paused`. A scheduled job has an RFC 3339 start time
there. During active pause cleanup, the previous state and a `pausing`
message remain visible until work actually stops.
`priority` records the requested scheduling tier. Analysis multipart responses
wait once for this same durable scheduler and return their job ID by default.
Send `Prefer: respond-async` to receive the job ID while it runs.

Proto: `packages/proto/schemas/image-tools/v1/jobs/jobs.proto`.

### `POST /vrooli.image_tools.v1.jobs.JobsService/GetJob`

Return the current record for one job.

| | |
|---|---|
| **Request** | `GetJobRequest { id: string }` |
| **Response** | `GetJobResponse { job: Job }` |
| **Errors** | `not_found` — no job with that id |
| **CLI** | `image-tools jobs get <id>` |

`Job.result_meta` on failed/canceled AI jobs can include the namespaced
`gateway_execution_evidence_v1` partial receipt record. It is not a successful
result or complete cost total; `result_ref`/`result_refs` remain empty.

`result_meta.failure_kind` groups failures into `invalid_input`, `interrupted`,
`capacity`, `safety_unavailable`, `refused` and `fault`. For refusals,
`refusal_reason` can identify a route constraint such as `spending`,
`spending_unavailable`, `consent`, `backend_unavailable` or `cooldown`.
A missing analysis backend needs local setup. Use the separate
`safety_review` verdict to handle withheld outputs.

### `POST /vrooli.image_tools.v1.jobs.JobsService/WaitJob`

Block server-side until the job reaches a terminal state, then return it.
A client disconnect does NOT affect the job. This is the canonical wait
verb — never poll `GetJob` in a loop. A restart can interrupt the wait with
`unavailable`. Reconnect using the same job ID.

| | |
|---|---|
| **Request** | `WaitJobRequest { id: string }` |
| **Response** | `WaitJobResponse { job: Job (terminal) }` |
| **Errors** | `not_found` — no job with that id<br>`canceled` — the client canceled the wait (the job continues server-side) |
| **CLI** | `image-tools jobs wait <id>` |

### `POST /vrooli.image_tools.v1.jobs.JobsService/ListJobs`

Read the current owner’s jobs, newest first. Use the opaque cursor to continue a page.

Set `activity` to true to include every active job on the first page, then
up to `limit` terminal jobs ordered by completion time, newest first.
Subsequent pages contain only terminal jobs. Keep the same `activity`
value when continuing from `next_cursor`.

When a worker stops and the final status cannot be committed, the affected
row reports `JOB_STATE_UNSPECIFIED` with `result_meta.outcome_unavailable=true`.
Other jobs remain visible. Get, wait and watch return `unavailable` for the
unconfirmed job. Check saved work and storage before starting again.

| | |
|---|---|
| **Request** | `ListJobsRequest { limit: int32 (0 = 100, maximum 500), cursor: string, activity: bool }` |
| **Response** | `ListJobsResponse { jobs: Job[], next_cursor: string }` |
| **CLI** | `image-tools jobs list [--limit <n>]` |

### `POST /vrooli.image_tools.v1.jobs.JobsService/CancelJob`

Abort a job: a running job's context is canceled; a still-queued job is
marked canceled immediately. Returns the post-cancel record.

| | |
|---|---|
| **Request** | `CancelJobRequest { id: string }` |
| **Response** | `CancelJobResponse { job: Job }` |
| **Errors** | `not_found` — no job with that id |
| **CLI** | `image-tools jobs cancel <id>` |

### `POST /vrooli.image_tools.v1.jobs.JobsService/WatchJob` (server stream)

Stream progress events for a job until it reaches a terminal state. The
first event reports current state even for a queued or paused job. During
quiet periods a heartbeat repeats the last event with its original timestamp
every 15 seconds. Only a terminal event signals completion. If a stream ends
early, reconnect to `WaitJob` with the same ID. Disconnecting leaves work
running.

| | |
|---|---|
| **Request** | `WatchJobRequest { id: string }` |
| **Response** | `stream ProgressEvent { job_id, state, progress, message, at }` |
| **Errors** | `not_found` — no job with that id |
| **CLI** | `image-tools jobs watch <id>` |

---

## Models (registry read + enable/disable)

The `models` domain is the read, doctor, enable/disable, and weight-management
surface over the declarative model registry (`api/internal/models`). The
license-verified seed catalog is the read-only baseline; runtime enable/disable
state, install records, custom local entries, and per-operation default pins are
overlaid in SQLite.

Proto: `packages/proto/schemas/image-tools/v1/models/models.proto`.

### `POST /vrooli.image_tools.v1.models.ModelsService/ListModels`

Return catalog entries, optionally filtered to one operation, with
effective (overlay-aware) enabled state.

| | |
|---|---|
| **Request** | `ListModelsRequest { operation: string (optional) }` |
| **Response** | `ListModelsResponse { models: Model[] }` |
| **Errors** | `invalid_argument` — unknown operation filter |
| **CLI** | `image-tools models list [--operation <op>]` |

### `POST /vrooli.image_tools.v1.models.ModelsService/GetModel`

Return one catalog entry by id with effective enabled state.

| | |
|---|---|
| **Request** | `GetModelRequest { id: string }` |
| **Response** | `GetModelResponse { model: Model }` |
| **Errors** | `not_found` — no model with that id |
| **CLI** | `image-tools models get <id>` |

### `POST /vrooli.image_tools.v1.models.ModelsService/ListOperations`

Return the registry operation vocabulary in declaration order.

| | |
|---|---|
| **Response** | `ListOperationsResponse { operations: string[] }` |
| **CLI** | `image-tools models operations` |

### `POST /vrooli.image_tools.v1.models.ModelsService/SelectModel`

Preview which enabled model would run for an operation on the probed host
(honoring the per-op default and any override) without executing. Host
facts come from `vrooli host inventory` via `vrooli-cli-go`.

| | |
|---|---|
| **Request** | `SelectModelRequest { operation: string (required), override_id: string (optional) }` |
| **Response** | `SelectModelResponse { model: Model, gpu_viable: bool, reason: string, warnings: string[] }` |
| **Errors** | `invalid_argument` — unknown operation or invalid override<br>`failed_precondition` — no enabled model can run for the op on this host<br>`internal` — host probe or model-state load failure |
| **CLI** | `image-tools models select <operation> [--override <id>]` |

### `POST /vrooli.image_tools.v1.models.ModelsService/SetModelEnabled`

Override a model's enabled state over the read-only seed catalog. The override
records its author (`actor`, default `api`), time, `reason` and the seed's flag at
that moment; a later seed change supersedes it unless `pinned` (a pin needs a
`reason`). The returned `Model.override` carries the provenance and its relation to
the seed (`agrees`, `contradicts_seed`, `superseded`).

| | |
|---|---|
| **Request** | `SetModelEnabledRequest { id: string, enabled: bool, actor: string, reason: string, pinned: bool }` |
| **Response** | `SetModelEnabledResponse { model: Model }` |
| **Errors** | `not_found` — no model with that id<br>`invalid_argument` — a pin with no reason<br>`internal` — override persistence failure |
| **CLI** | `image-tools models enable <id> [--disable] [--reason ...] [--pin]` |

### `POST /vrooli.image_tools.v1.models.ModelsService/ClearModelOverride`

Drop a model's override so it follows the seed again.

| | |
|---|---|
| **Request** | `ClearModelOverrideRequest { id: string }` |
| **Response** | `ClearModelOverrideResponse { model: Model }` |
| **Errors** | `not_found` — no such model, or it has no override |
| **CLI** | `image-tools models reset <id>` |

### Verdicts and ratings

Every `Model` carries `verdict` (roll-up) and `verdicts` (one per operation, with a
grade, a one-line reason and evidence pointers); `CandidateModel`, `Resolution` and
`SelectModelResponse` carry the verdict of the model they name, and
`AIOperationInfo.default_model_id` / `default_verdict` come from the same selection
code as `SelectModel`. `JobsService` adds `RateJob`, `ClearJobRating` and
`ListJobRatings`; `Job.rating` is set when the job is rated. See
[Verdicts](model-registry.md#verdicts-what-works-and-what-is-not-recommended).

### `POST /vrooli.image_tools.v1.models.ModelsService/ListBlocklist`

Return every catalog gate with its reason: `gate: "license"` entries refuse
only the rights uses in `gated_uses` (never normal local inference);
`gate: "exclusion"` entries are never seeded (`exclusion_kind`: `safety`,
`technical`, `hardware_fit`).

| | |
|---|---|
| **Response** | `ListBlocklistResponse { entries: BlocklistEntry[] }` |
| **CLI** | `image-tools models blocklist` |

### `POST /vrooli.image_tools.v1.models.ModelsService/DoctorCatalog`

Return model-catalog integrity findings. The doctor checks that enabled
weight-backed seed models have direct `source.assets[]` entries with artifact
`kind` and positive `min_bytes`, every operation has at least one installable
enabled model, seed ids do not overlap an exclusion, license-gated seed rows
keep the gated uses refused in their rights record, and checksum metadata is
coherent. A restrictive license on an enabled model is an `info` finding:
normal local use is allowed and only monetized, hosted and redistributed use
stay refused.

| | |
|---|---|
| **Response** | `DoctorCatalogResponse { ok: bool, findings: CatalogFinding[] }` |
| **CLI** | `image-tools models doctor` |

### `POST /vrooli.image_tools.v1.models.ModelsService/GetModelStorage`

Report model-weight storage (read-only): free bytes on the models filesystem,
headroom above the 50 GiB shared disk floor, the pressure mode
(`ample`/`adaptive`/`reserve_deficit`), the adaptive idle threshold
(`-1` when ample), every installed weight-backed model in offload-priority
order with its bytes, last-use basis, idle time, re-acquisition estimate,
protections and current selection, and the newest offload receipts. See
[model-registry.md](model-registry.md#installing-and-removing-weights).

| | |
|---|---|
| **Request** | `GetModelStorageRequest { receipt_limit?: int32 }` (default 20) |
| **Response** | `GetModelStorageResponse { report: ModelStorageReport, receipts: ModelOffloadReceipt[] }` |
| **Errors** | `internal` — storage facts unreadable<br>`unimplemented` — storage owner not wired |
| **CLI** | `image-tools models storage [--receipts N]` |

### `POST /vrooli.image_tools.v1.models.ModelsService/OffloadModels`

Evaluate the adaptive offload policy. `apply=false` (the default) is a
dry-run returning the plan. `apply=true` removes the selected weights through
the installer (the model's exclusive use lease is the final in-use guard) and
returns one durable receipt per attempt (`removed`/`skipped`/`failed`).
`model_ids` restricts the pass to named models, bypassing the idle threshold
but never a protection. `need_bytes` previews making room for an acquisition.

| | |
|---|---|
| **Request** | `OffloadModelsRequest { apply: bool, model_ids: string[], need_bytes: uint64 }` |
| **Response** | `OffloadModelsResponse { report: ModelStorageReport, receipts: ModelOffloadReceipt[], applied: bool }` |
| **Errors** | `not_found` — a named model does not exist<br>`internal` — policy evaluation failed |
| **CLI** | `image-tools models offload [--model <id>]... [--need-bytes N] [--apply]` |

### `POST /vrooli.image_tools.v1.models.ModelsService/SetModelKeep`

Pin (`keep=true`) or unpin a model. A kept model is never offloaded by the
adaptive policy or a targeted offload; explicit `RemoveModel` still works.

| | |
|---|---|
| **Request** | `SetModelKeepRequest { id: string, keep: bool, reason?: string }` |
| **Response** | `SetModelKeepResponse { id: string, kept: bool }` |
| **Errors** | `not_found` — no model with that id |
| **CLI** | `image-tools models keep <id> [--reason …]` / `image-tools models unkeep <id>` (or `keep --unkeep`) |

### `POST /vrooli.image_tools.v1.models.ModelsService/DoctorBackends`

Return backend readiness rows for the runtime provider registry plus every
enabled backend family declared by the model catalog. The doctor checks host
software presence, flags catalog-declared families with no registered runtime
provider, and returns provisioning guidance; hardware fit is reported by
`SelectModel`.

| | |
|---|---|
| **Response** | `DoctorBackendsResponse { ok: bool, backends: BackendStatus[] }` |
| **CLI** | `image-tools backends doctor` |

---

## Adding a new endpoint

The endpoint surface is generated from the proto contracts and the API
module registry — never hand-edited into `.vrooli/endpoints.json`.

1. **Author the proto.** Add the RPC + messages to
   `packages/proto/schemas/image-tools/v1/<domain>/<domain>.proto`. Prefer
   a Connect-RPC method; only use a REST path with an allowed `RESTReason`
   (multipart upload, webhook receiver, third-party shape, ops probe). Run
   `cd packages/proto && make generate && make lint`.
2. **Implement the handler.** Add `api/handlers/<domain>/` with a
   `connect_handler.go` implementing the generated `*ServiceHandler`
   interface and a `module.go` exporting `Module(...)`, `Schema()`, and the
   `Endpoints` descriptors (reference the generated `*Procedure` constants
   so a renamed RPC breaks the build).
3. **Register it.** Add the domain to `api/internal/modules/registry.go`
   (`AllEndpoints`, `AllProtoFiles`, `AllSchemas`) and wire its runtime
   `Module(...)` into `main.go`'s `server.New(...)` call.
4. **Mirror the CLI.** Add the command(s) to `cli/manifest.json` + a
   `cli/domains/<domain>/` package, and add matching rows to
   `api/cmd/gen-endpoints/cli_commands_seed.json`. Run `make endpoints`.

The global parity test (`TestProtoConnectParity`) asserts every proto RPC
has exactly one endpoint descriptor; `gen-endpoints` rejects unjustified
REST paths and unseeded CLI commands.

## Cross-references

- [`cli-commands.md`](cli-commands.md) — the CLI commands these endpoints mirror
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — domain-module + transport architecture
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — the testability seams behind these handlers
- `packages/proto/schemas/image-tools/v1/` — the wire-contract source of truth
