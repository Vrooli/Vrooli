# Ollama Resource

Managed Ollama runtime for local model serving and inference workloads.

## Intent

- Resource ID: `ollama`
- Category: `ai`
- Driver: `managed-service` (checksum-verified native artifact)
- Portability tier: `build-verified`

## Use Cases

- Serve local models for private or offline scenario workflows.
- Provide local chat, generation, and embedding endpoints to scenarios.
- Reduce dependence on hosted AI providers for development and internal tooling.

## Architecture

This resource follows the `managed-service` structure. Ollama runs under the
shared Vrooli supervisor from a checksum-verified native artifact; there is no
host-systemd install, Docker fallback, or `lib/` shell layer.

- `resource.json` is the declarative authority for lifecycle, runtime, ports, exports, health, and freshness metadata.
- `model-policy.json` is the declarative authority for Ollama roles, concrete model catalog entries, capacity estimates, and estimate provenance.
- `cli/` is the thin binary entrypoint and delegated command wiring surface.
- `cli/internal/` is the default home for Ollama-specific Go logic when the manifest and shared control plane are not enough.

The intended escalation path is:

1. express behavior in `resource.json`
2. rely on the shared `vrooli resource ...` control plane
3. add Ollama-specific Go code under `cli/internal/...` only where specialization is real
4. add custom CLI commands only when the resource truly needs resource-local operator actions beyond the standard lifecycle surface

Current internal package boundaries:

- `cli/internal/install`: install/bootstrap helpers unique to Ollama
- `cli/internal/runtime`: runtime and model-state shaping helpers
- `cli/internal/status`: richer Ollama status interpretation
- `cli/internal/health`: Ollama-specific probe helpers
- `cli/internal/env`: environment export and derived-config helpers
- `cli/internal/ensure`: model auto-provisioning triggered by scenario dependencies

## Usage

```bash
# Install or update the resource contract
vrooli resource install ollama

# Check status through the shared control plane
resource-ollama status

# Default API endpoint
curl http://localhost:11434/api/tags
```

## Model provisioning

`model-policy.json` defines the shared model roles that scenarios should use
instead of hard-coding concrete model names:

| Role | Current model | Purpose |
|---|---|---|
| `embedding.default` | `nomic-embed-text:latest` | semantic search embeddings |
| `chat.small` | `qwen3.5:4b` | low-memory local generation |
| `chat.default` | `qwen3.5:4b` | default local chat, synthesis and structured extraction; shares the resident 4B runner |
| `chat.quality` | `qwen3.5:9b` | opt-in higher-quality generation; loads on demand and unloads when idle |
| `summarize.default` | `qwen3.5:4b` | text distillation and summaries (3B/1.7B fallbacks) |
| `summarize.audio_tools` | `qwen3:1.7b` | Audio Tools compact summaries; Qwen3.5 4B is the quality fallback |
| `rerank.llm_fallback` | `qwen3.5:4b` | fallback reranking when the reranker resource is unavailable |
| `classify.routing` | `qwen3.5:4b` | structured routing and classification |
| `code.local` | `gemma4:12b` | local code-specialized generation (tool-calling capable) |
| `write.default` | `gemma4:12b` | local prose and editorial writing |
| `write.human.local` | `amkemma-write:3.3-q4` | local human-voice short-form writing for the `write.human` gateway lane |
| `vision.default` | `qwen3-vl:4b` | local visual understanding |
| `chat.uncensored` | `huihui_ai/granite4.1-abliterated:8b` | explicit-only unrestricted local chat; never a default target |

The catalog includes static capacity estimates today. Each estimate carries
provenance and confidence so later `/api/show`, `/api/ps`, and measured-profile
ingestion can update the same fields without changing the schema.

Scenarios declare the Ollama models they need in their `.vrooli/service.json`
under the `ollama` dependency block:

```json
"ollama": {
  "type": "ollama",
  "enabled": true,
  "required": false,
  "startup_policy": "try_start",
  "model_roles": [
    "embedding.default",
    {"role": "chat.default", "reason": "answer synthesis"}
  ]
}
```

Direct concrete models remain an escape hatch, not the preferred path. Use
`models` only with exception metadata:

```json
"models": [
  {
    "name": "gemma4",
    "tag": "12b",
    "reason": "code-specialized local generation",
    "owner": "agent-manager",
    "review_after": "2026-09-01"
  }
]
```

The singular `model` field is deprecated and is kept only so old manifests can
surface a warning instead of failing abruptly.

On `vrooli scenario start`, the orchestrator passes the Ollama dependency block
to `resource-ollama ensure --config-base64 <base64-json>`. The ensure verb:

1. Resolves `model_roles` through `model-policy.json`.
2. Emits warnings for deprecated `model` usage and direct `models` exceptions.
3. Lists installed tags via `GET /api/tags` (fast, ~10ms).
4. Computes the missing set.
5. Preserves installed models without a pull. A missing-model pull requires a
   shared disk-job admission before the request starts; the production CLI
   adapter reserves the model-store peak and binds acquisition to the managed
   daemon lifecycle lock.
6. An admitted pull must finish its stream and verify installed inventory and
   cleanup before the disk lease can complete. Scenario startup continues to
   apply the configured `startup_policy` to an `ensure` refusal.

Direct invocation (e.g. while debugging):

```bash
resource-ollama ensure --config-base64 $(echo -n '{"model_roles":["chat.default"]}' | base64)
```

All log lines from the ensure path are prefixed with `ollama-ensure:` so
`grep` over `vrooli logs` surfaces the auto-provisioning flow cleanly.

## Policy metadata

`resource-ollama policy` is the programmatic interface for role and model facts
stored in `model-policy.json`. Use it from scripts and shared helpers instead
of copying dimensions, context windows, or capacity estimates into consumers.

```bash
resource-ollama policy resolve --role embedding.default --json
resource-ollama policy resolve --role embedding.default --field embedding_dimensions
resource-ollama policy resolve --model nomic-embed-text:latest --json
resource-ollama policy roles --json
resource-ollama policy models --json
resource-ollama policy constraints --json
```

The JSON form is the stable contract. A resolved role includes the selected
model, required and provided capabilities, embedding dimensions when the model
supports embeddings, context-window tokens when the model supports generation,
capacity estimates, provenance, schema version, and the policy file path. The
scalar `--field` form is only for simple shell paths.

### Embedding retargeting

Embedding roles are stable inputs; resolved model names and dimensions are
policy facts. When an embedding role changes, stored vectors must be treated as
stale even if the new model has the same dimension, because equal dimensions do
not imply the same vector space.

Use the dry-run planner before changing production stores:

```bash
resource-ollama policy retarget-plan \
  --role embedding.default \
  --old-model <previous-resolved-model> \
  --old-dimensions <previous-dimensions> \
  --old-schema-version <previous-policy-schema-version> \
  --store qdrant:<collection> \
  --store postgres:<table>.<embedding_column> \
  --json
```

The planner classifies the change as no-op, same-shape re-embed, or
incompatible shape. Incompatible changes require shadow storage with the new
dimension, regeneration, validation, and cutover. The command is intentionally
dry-run only; destructive apply requires store-specific backups and validation.

Postgres-backed pgvector tables should pair each embedding column with
`embedding_metadata` rows carrying `embedding_role`, `embedding_model`,
`embedding_dimensions`, `embedding_policy_schema_version`,
`source_content_hash`, and `generated_at`. SQL schemas must not hard-code
current Ollama dimensions; the metadata records what generated existing rows
and lets the retarget planner find stale vectors.

## Resource limits and concurrency

Defaults are tuned for a single-host workstation:

| Setting | Default | Where set | Override path |
|---|---|---|---|
| Host memory budget | `8192 MiB` | `requirements.ram_mb` and model policy | Select a smaller model role or adjust the declared policy after measurement |
| Concurrent requests per runner | `1` | `managed_service.environment.OLLAMA_NUM_PARALLEL`; the gateway gives each resident model and the shared turnover slot that many admission slots | Same — edit and restart |
| CPU threads per gateway request | `4` | Gateway resource budget; applied when omitted and larger overrides are rejected | Change the budget constant and tests after measurement |
| Loaded-model slots | resident models + 1 (`2`) | `managed_service.environment.OLLAMA_MAX_LOADED_MODELS`, derived from `residency` in `model-policy.json` (a test fails when they disagree) | Change `residency.resident_roles`, update the slot count, restart |
| Per-model idle unload | resident roles stay loaded; other models unload after `600` s idle | `residency` in `model-policy.json`, applied to every request by the activity edge | Edit the policy; the edge reloads it within 5 s |

The 12 GiB VRAM cap is intended to keep one 7-8B model resident plus headroom;
the separate 8 GiB host RAM requirement is the resource's audited reservation.
The gateway sends a four-thread default to Ollama for each
generation request and refuses a larger override unless the resource budget is
raised explicitly. Per-model residency comes from the policy's `residency`
block: the activity edge sets each request's `keep_alive` to `-1` for the
primary models of `resident_roles` and to `idle_unload_seconds` for every other
model, so a large model unloads once it goes unused while the shared small
models stay loaded. A caller's explicit `keep_alive: 0` is honored.
OpenAI-compatible `/v1` requests ignore a body `keep_alive` (Ollama 0.30.10
leaves them at the daemon default), so after each burst of them the edge sends
one native load-only request that sets the model's policy `keep_alive`; it
never reloads a model that has already left `/api/ps`. The daemon default
(`OLLAMA_KEEP_ALIVE=-1`) covers only requests the edge cannot read, and the
shared capacity `idle_unload_ttl_seconds` still reclaims the whole runtime when
it is idle.

`resource-ollama models callers [--model <name>] [--json]` shows who sends
requests for each model: the activity edge names each loopback caller by its
Vrooli scope and executable (for example
`scenario:ai-gateway-start-api/ai-gateway-api` or `agent:codex/opencode`) and
records counts and last-seen in the shared `model-usage.json`.
The shipped policy also supplies conservative default output budgets for every
generation role (512 for small/vision, 1024 for summarize, 2048 for default
chat, 256 for routing/rerank, 4096 for code, and 8192 for writing). An explicit
`--max-tokens` remains an operator-visible override; callers should only use it
when the larger budget is intentional.

## Capacity planning

OpenCode's `local-model select` flow uses Ollama-owned `capacity
reserve-model`, `confirm-model-reservation`, and `release-model-reservation`
commands to hold a VRAM claim for the target model and currently resident
models across startup, acquisition, and the first live inference checks. The
reservation owner asks the shared capacity broker for strict no-reclaim
admission before startup. The reserved amount is the ledger's sized amount for
the model: the model tag is its rung, the declared figure is that rung's amount
in `resource.json` (or the policy's `vram_gb_estimate` for a model the ladder
does not list), and a settled footprint sets it. Confirmation admits any
remaining target bytes even when the target is already partially resident.
The managed resource starts with the confirmed claim. An abandoned
reservation expires automatically.

The capacity companion treats the sum of `/api/ps` model sizes as a lower
bound. The broker independently verifies GPU processes on the device and
includes their runtime overhead when correcting the claim. A dynamic claim
can shrink only after Ollama reports idle for the full grace period, with
complete owner attribution and no pending reservation. A verified zero
releases the claim. An unavailable API or missing measurement preserves it.
If a named placement leaves while other models stay loaded, the reporter
checks all matching labels against that same inventory. A degraded claim
can return to measured usage only when every matching model is gone,
the server is idle and the placement has held its budget for the full
grace period since admission or its last size change. Work on remaining
models does not extend a departed model’s reservation. An unnamed model prevents this correction.
Polling never grants space for a future model load.

After updating the installed CLI on Linux, check the running capacity reporter
from the host. A long-lived reporter can still be running the old executable.

```bash
resource-ollama capacity-sync refresh --check
resource-ollama capacity-sync refresh
resource-ollama capacity-sync refresh --check
```

The first check reports `would_refresh` for an outdated reporter. Refresh
verifies the managed parent, reporter records, service scope, executable and
arguments before replacing that reporter alone. It leaves the daemon, loaded
models, activity edge and bridge running. On `refreshed`, only the reporter
`pid` should differ from `previous_pid`. Confirm the same `parent_pid` across
all three results and `current` on the last check. An already current reporter
keeps its PID. Missing or conflicting ownership evidence stops the refresh.

Verify accounting separately with the returned `parent_pid` and inspect the
active claim after the next poll.

```bash
parent_pid=$(resource-ollama capacity-sync refresh --check | jq -er 'select(.action == "current") | .parent_pid')
resource-ollama capacity-sync --once --parent-pid "$parent_pid"
vrooli capacity list --owner ollama --active --json
```

A failed observation, ledger operation or GPU attribution check exits nonzero.
The managed polling loop logs the failure and retries on the next interval.

Use the planner before adding a new Ollama dependency or when reviewing model
churn across scenarios:

```bash
resource-ollama capacity plan --scenario prompt-manager
resource-ollama capacity plan --all-scenarios --json
```

The planner reads scenario `.vrooli/service.json` Ollama dependency blocks,
resolves `model_roles` through `model-policy.json`, adds documented direct
model exceptions, samples the shared host inventory, and best-effort reads
Ollama `/api/tags` plus `/api/ps`. It reports distinct model demand, installed
and loaded models, estimated disk/RAM/VRAM usage, policy estimate provenance,
runtime settings, and warnings for direct models, low-confidence estimates, and
likely unload/reload churn. It exits non-zero when resident model estimates
exceed the configured runtime or host policy budget.

## Gateway access (callers)

Scenarios MUST reach Ollama through the resource CLI, not by constructing
`/api/embeddings` / `/api/generate` URLs directly. The CLI fronts the daemon
with host-wide cross-process admission that mirrors the daemon's runners, so the
fleet of scenarios cannot overwhelm the daemon even when individual scenarios
forget to bound their own fan-out. Each resident model has its own pool of
`OLLAMA_NUM_PARALLEL` slots, so an embed never waits behind a generate on
another model; every non-resident model shares one turnover pool, so two large
models never load at once:

```bash
resource-ollama gateway embed    --role embedding.default --json --input "hello"
resource-ollama gateway generate --role chat.default      --json --prompt "say hi"
resource-ollama gateway chat     --role summarize.default --json --system "Be concise" --prompt "summarize this"
```

For a bounded indexing batch, `gateway embed --input-json-stdin` accepts
`{"inputs":[...]}` with at most 64 inputs and 1 MiB total. It sends one
request through the model's admission pool. Every embed call uses Ollama's
`/api/embed`, which returns L2-normalized vectors (same direction as the retired
`/api/embeddings` vectors, so cosine search is unchanged). An input longer than
the model's runner context is truncated at the tail rather than failing; the
JSON response reports `input_limit_tokens`, and for a single input `truncated`.
The response retains `embeddings` plus `admission_wait_ns`,
`provider_duration_ns`, and Ollama's total/load/prompt timings.

### Runner options are owned here

Ollama restarts a model's runner whenever a request carries different load
options (`num_ctx`, `num_batch`, `num_gpu`, `main_gpu`, `use_mmap`,
`num_thread`). Callers therefore never send them. The values live in
`cli/internal/runtimeprofile/profile.json`; the daemon applies them to every
runner through `managed_service.environment` (`OLLAMA_CONTEXT_LENGTH`, and
`LLAMA_ARG_THREADS` for the four-thread CPU budget), and a test binds the two.
A model that needs a larger runner context declares it in the profile; the
gateway sends it and the public activity edge replaces whatever load options a
caller sent (OpenCode included) with exactly that, so every path shares one
runner. Clients that reach the daemon without either path (OpenAI-compatible
`/v1` requests cannot carry options) get the server default; `runtime status`
shows the resulting restarts.
`--cpu-only` is the one sanctioned variant; it replaces a loaded GPU runner for
that model, so use it only for deliberate CPU runs. `resource-ollama runtime
profile` prints the declared values and `resource-ollama runtime status
[--window 1h] [--fail-on-drift]` counts runner starts, option-drift restarts,
evictions, thread-budget misses and oversized embedding inputs from the daemon
log. The AI Gateway conformance rule `AI_OLLAMA_RUNTIME_OPTIONS` flags callers
that set these options.

For a temporary CPU generation with a placement receipt, combine
`gateway generate --cpu-only --require-worker-digest <sha256> --one-shot --json`.
The resource checks the installed digest, verifies the active worker reports
zero VRAM, and confirms the worker has unloaded before releasing the result.
One-shot generation refuses to replace an already loaded target.

These gateway inference commands always verify a direct loopback Ollama
endpoint, including when called without `--require-loopback`. A configured
non-loopback `OLLAMA_BASE_URL` or `OLLAMA_HOST` is refused before a provider
request; the compatibility flag does not enable or disable that check.

`gateway generate` and `gateway chat` accept `--context-budget <n>` to refuse a
request whose estimated prompt plus `--max-tokens` exceeds `n` tokens. It is an
admission limit only: it never changes the runner, and it may not exceed the
runner context the profile declares. The JSON response includes Ollama's
`total_duration_ns`, `load_duration_ns`, `prompt_eval_*`, and
`eval_duration_ns` fields so a benchmark can distinguish model-load, prompt
evaluation, and token-generation durations. Generation, chat, and embedding
JSON also report the gateway semaphore's `admission_wait_ns` and the resource
client's `provider_duration_ns`; embedding includes prompt-evaluation duration
when Ollama reports it. The buffered generate/chat calls explicitly emit
`ttft_available:false`, because their upstream requests use `stream:false` and
do not observe a first-token boundary.

The additive `request_telemetry` object is the versioned handoff envelope
(`ollama.resource.gateway.v1`). It carries operation, policy role, resolved
model, runtime-profile version, effective context window, output budget, queue
wait, resource HTTP duration, Ollama load/prompt/decode/total timings, token
counts, and the same host snapshots. Consumers should group by role and model
from this object rather than infer role from a model tag. Its status fields
make the resource boundary explicit: `ttft_status` is buffered/unavailable
(embedding is not applicable), `gateway_queue_status` and `route_total_status`
are outside this resource's scope, and `vram_status` is not collected here.
The legacy flat fields remain for existing callers.

When JSON output is requested, calls include `host_pressure_before` and
`host_pressure_after` samples with timestamps, total and available memory,
total and free swap, and Linux CPU, memory, and I/O PSI `avg10` values when
present. Missing kernel signals remain omitted; sampling failure does not fail
or change the inference request. These are aggregate host context samples, not
per-process attribution or GPU memory measurements. PSI `avg10` describes the
preceding rolling 10-second interval, not pressure caused by this request alone.

For an isolated local inference, add `--one-shot --timeout 90s`. Loopback is
verified by default. The command refuses a model already resident, sends
`keep_alive: 0`, and returns JSON only after confirming the model left `/api/ps`.

Vision callers use the same gateway boundary with a JSON envelope on standard
input; image bytes never travel in argv or logs:

```bash
resource-ollama gateway generate --role vision.default --input-json-stdin --json <<'JSON'
{"prompt":"Describe this image briefly.","images":[{"media_type":"image/png","data_b64":"...base64..."}]}
JSON
```

The gateway enforces the selected model's declared image capability and
bounded image count/size. `--cpu-only` is available for an explicit direct
model fallback or validation run; it sets Ollama's `num_gpu` option to zero.
The limits can be tuned with `OLLAMA_GATEWAY_MAX_IMAGES` and
`OLLAMA_GATEWAY_MAX_IMAGE_BYTES`.

`--role` and `--model` are mutually exclusive. Use `--role` for normal
scenario runtime calls so model changes stay centralized in `model-policy.json`.
Keep `--model` only for explicit direct-model exceptions and tests.

If `resource-ollama` is not on `$PATH` or the daemon is unhealthy, the gateway
fails fast with a structured error. There is no HTTP fallback by design.

The resource readiness probe is intentionally stricter than a process or
`/api/tags` liveness check: `resource-ollama health-ready` remains unhealthy
until the daemon has at least one installed model that can serve requests.

## Notes

- Keep `cli/main.go` thin. Do not treat it as the implementation surface for model workflows.
- Keep runtime storage rooted in `${RESOURCE_*_DIR}` paths rather than repo-local mutable directories.
- New logic lands in Go under `cli/internal/...`; deployment and management stay in the shared managed-service driver and `resource.json`.
- Keep user-facing model and API guidance in the existing docs set, and use [docs/OPERATIONS.md](docs/OPERATIONS.md) as the architecture boundary for future migrations.
## Maturity

M5 (2026-08-15): the managed-service lifecycle, readiness, platform gates,
capacity profile, Go CLI tests, and Search Hub consumer evidence are covered by
the fleet contract. See [the full assessment](docs/maturity-assessment.md) for
the per-dimension score and deliberately conditional or unsupported targets.

## Exact local GGUF import

`ollama models import-gguf` accepts one exact local GGUF, admits its model-store
growth through the shared disk broker, uploads it by content digest, creates a
new tag, and verifies the result without editing role policy. Ollama's create API
re-encodes the uploaded GGUF under a new layer digest, so the importer binds both
the source blob digest and the created layer digest. The receipt records
`source_layer_rewritten: true` and requires the source blob to remain present.
This keeps the import digest-bound without pretending the runtime layer is
byte-identical to the uploaded file.

The imported tag is not role-eligible until a Model Forge serving plan (or an
equivalent owner policy change) adds it. `ollama models evict` refuses a loaded
model; unload it first with `ollama models unload-idle --model <name>`.

