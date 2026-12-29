# CLI Commands — Image Tools

The CLI sends requests to the running Image Tools service. Pixel processing,
model selection, decisions, job execution and storage belong to the API.

The CLI binary is built from `cli/`, installed by `make setup` to
`~/.vrooli/bin/image-tools`, and rebuilt automatically when its
sources change (cli-core's stale-detection rebuilds before any command
that touches the API).

## Command discovery

Use [the tool reference](tools.md) for a command by task or
`image-tools tools list --json` for the running service's exact input schemas.
[The tool list](../../api/internal/capability/manifests.seed.json) declares the
tool commands. [commands.json](../../cli/commands.json) holds the other
commands. `make capability-gen` combines them into the
[CLI manifest](../../cli/manifest.json) consumed by cli-core, Prompt Manager
and Program Runtime. Each command describes its arguments, permissions,
effect and binding. The CLI tests check them against the registered handlers.

Program Runtime can invoke unary Connect procedures directly. Commands that
upload local files use a handler family for the shared upload protocol.
`jobs watch` uses the streaming client.

Set the shell variables for job, library, asset and operation IDs to the identifiers from your own run before using these examples.

## Run a tool on a managed file

```sh
image-tools tools list --family edit --json
image-tools tools run resize --inputs '{"image":"inputs/swatch.png"}' --settings '{"width":480,"height":320,"fit":"stretch"}'
```

The `--inputs`, `--settings` and `--ai` flags each take one inline JSON
object. Use named ports in `--inputs`, controls from the tool schema in
`--settings`, and model or routing options in `--ai`. Program Runtime
accepts these objects directly in `image-tools/tools/run`.

Replace the example input with the managed reference returned by an upload
or a previous job. The server checks the caller's scope. Use the local
`ops` command for files on your computer. Supply a setting once.
Pass a UUID with `--operation-id` to retry a queued submission with the
same key and inputs.

Book art presets can return a saved run with several steps. Follow the
`steps.id` value from the first command with the second.

```sh
image-tools tools run book_art_cover --settings '{"prompt":"A green paper kite","width_in":6,"height_in":9}'
image-tools tools get RUN_ID
```

The response includes the current stage and the final managed reference
once the print is ready. For a single job, use `image-tools jobs get JOB_ID`.

## Work with saved steps

```sh
image-tools steps asset picture.png
image-tools steps list --kind draft
image-tools steps get DOCUMENT --revision REVISION
image-tools steps render DOCUMENT --revision REVISION
```

`steps create FILE` and `steps update DOCUMENT FILE` accept a JSON document.
Include `base_revision` on edits to detect a newer revision. Use
`steps restore DOCUMENT --revision REVISION` to return to an earlier one.
`steps preview FILE --out PATH` saves a preview to a new file. Use
`steps keep REF` to keep a result. Request `--remake` on a render only
when you mean to run a changed model step again.

For environment-variable precedence and CLI config-file shape, see
[`configuration.md`](configuration.md).

## Global flags (provided by cli-core)

Every command supports the following flags. **Do not reimplement them
in scenario commands.**

| Flag | Purpose |
|---|---|
| `--api-base <url>` | Override the API endpoint for this invocation |
| `--auto-start` | Run `vrooli scenario start image-tools` if the API is unreachable |
| `--json` | Emit machine-readable JSON instead of the human report |
| `--no-color` | Disable ANSI color (also respects the `NO_COLOR` env var) |
| `--color` | Force-enable color (overrides terminal detection) |
| `--help`, `-h` | Show command help |
| `--version`, `-v` | Show the CLI version |

## Built-in commands (auto-provided by `cli-core`)

### `image-tools status`

Health check. Calls `GET /health` and renders status + dependency
details. The output uses the **operational contract**:
`Status → Triage → Next Steps`.

```bash
image-tools status
image-tools status --json
```

### `image-tools configure <key> <value>`

Persist a setting to the per-user CLI config file (location resolved
per [`configuration.md`](configuration.md#cli-config-file)).

```bash
image-tools configure api_base http://localhost:15001/api/v1
image-tools configure token "$token"
```

Read values back without an argument:

```bash
image-tools configure api_base
```

## Scenario commands — `jobs` (durable async lifecycle)

Inspect and control server-owned durable jobs. `jobs wait` is the
canonical block-once verb — it blocks server-side until the job is
terminal and returns it. Never poll `jobs get` in a loop.

### `image-tools jobs get <id>`

Get the current record for one job. Calls `JobsService/GetJob`. Uses the
**data-retrieval contract**.

```bash
image-tools jobs get "$job_id"
```

### `image-tools jobs wait <id>`

Print the final job record using one [server-side wait](api-endpoints.md#post-vrooliimage_toolsv1jobsjobsservicewaitjob).
If the connection drops, use the same job ID to reattach.

```bash
image-tools jobs wait "$job_id"
```

### `image-tools jobs list [--limit <n>]`

List the current owner’s jobs, newest first. Defaults to one server page. With
an explicit limit the CLI follows `JobsService/ListJobs` cursors until it
reaches the requested count or the end of the history.

```bash
image-tools jobs list --limit 20
```

### `image-tools jobs cancel <id>`

Cancel a running or queued job. Calls `JobsService/CancelJob`. Uses the
**mutation contract**.

```bash
image-tools jobs cancel "$job_id"
```

### `image-tools jobs rate <id> --score <1-5> [--note <text>]`

Rate a succeeded job's output from 1 (poor) to 5 (excellent) with an optional note
(`JobsService/RateJob`). One rating per job; rating again replaces it. Ratings feed
the model verdicts. Uses the **mutation contract**. `jobs unrate <id>` removes it
(`ClearJobRating`) and `jobs ratings [--model <id>] [--operation <op>] [--limit <n>]`
lists them, newest first (`ListJobRatings`).

```bash
image-tools jobs rate 7f3c --score 4 --note "kept the face, hair colour drifted"
image-tools jobs ratings --model flux-2-klein-4b
```

### `image-tools jobs watch <id>`

Stream a job's progress until it reaches a terminal state. Consumes the
server-streaming `JobsService/WatchJob` RPC, so it is appended outside
the manifest path in `register.go` and recorded in the manifest's
`omitted[]` array. `--json` emits one `ProgressEvent` per line.

```bash
image-tools jobs watch "$job_id"
```

### `image-tools jobs download <id> [--index <n>] --out <path>`

Fetch one result of a finished job by job id through the managed blob
endpoint (`GET /api/v1/blobs/{key}`), instead of copying files out of the blob
directory. `--index` selects a variation when the job produced several
(`result_refs`); it defaults to `0`, and `result_ref` is the first entry.

```bash
image-tools jobs download "$job_id" --out result.png
image-tools jobs download "$job_id" --index 2 --out variation-3.png
```

## Image models and analysis

`ai` commands submit durable jobs. Use `--wait` to wait for the server and
download a released result. Analysis commands return structured data and
record the finished job. Each tool's settings, accepted choices and local
file arguments come from the [tool list](tools.md).

With `--wait`, the CLI prints the job ID on stderr in human mode. Run
`image-tools jobs watch "$job_id"` to follow admission and execution.
`image-tools jobs get "$job_id"` reports why a capacity request is waiting.
The final `--wait --json` receipt includes the execution tier and, when
available, `gpu_claim_bytes`, `gpu_residency` and `inference_placement`.
In Activity, expert mode shows the broker amounts and worker measurements
under **Job details**. See [Klein 4B memory](model-registry.md#klein-4b-memory)
for the difference between a GPU grant and the worker's measured peak.

Inspect a proposed model choice before submitting a job.

```sh
image-tools ai generate --explain
image-tools ai pose source.jpg --explain
image-tools ai book-art-cover --help
```

Use `--op-params` for model options that have no dedicated flag. A given
setting can be supplied only once. The CLI checks numeric values, ranges,
and flags that depend on one another. The server validates the request,
including the selected model, resource requirements and permission decisions.

A book art preset returns a saved run. For a local print, provide a destination
with `--wait`. Width and height are the placed dimensions in inches. Omitted
dimensions come from the selected tool. The CLI checks the stage sequence,
pixel dimensions, resolution and print settings before saving the PNG.

```sh
image-tools ai book-art-cover --prompt "A green paper kite" --width-in 6 --height-in 9 --wait --out cover.png
```

These commands use the built-in image processing tools.

```bash
image-tools analyze probe in.png --json
image-tools analyze quality in.png --json
image-tools analyze duplicate in.png --json
image-tools ai naturalize in.png --wait --out naturalized.png
image-tools ai normal-map in.png --wait --out normal.png
```

`naturalize` uses the built-in provider and `normal-map` uses the computed
provider, so neither command requires model downloads or host AI packages.
Model-backed commands such as `generate`, `upscale`, `bg-removal`, `depth`, and
`colorize` keep the same submit/wait shape. When the selected model is an
enabled, rights-permitted catalog entry with a governed (non-manual) source and
its weights are missing, the job acquires them before it runs: the submit
response warns, the ETA includes the download, and `jobs get` shows
`acquiring weights for <id>: …` while the job is admitting. Pass
`--no-auto-acquire` to refuse instead. An installed model stuck at
`smoke_pending` (or `build_not_ready` / `needs_backend`) is revalidated by the
job the same way, without re-downloading valid weights. If other jobs' disk reservations block
the download, the job returns to the queue and retries. Manual, custom and
imported models, models whose artifacts cannot pass the load smoke, and models
whose backend is not provisioned still refuse at submit with actionable
install/provisioning guidance.

Two identity/appearance verbs follow the same shape:

```bash
# Masked clothing/hair/makeup restyle. Served by the enabled SD1.5-inpainting
# default, so it behaves like inpaint once the diffusers venv is provisioned.
image-tools ai garment-replace photo.jpg --mask outfit.png --prompt "leather jacket" --wait --out restyled.png

# Face swap: the input is the picture to edit, --reference is the photo that
# supplies the face. For several faces, the largest
# is replaced by default; --target-face N picks another, --all-faces swaps every
# face, --source-face N picks a face in the reference photo.
image-tools ai face-swap target.jpg --reference face.jpg --wait --out swapped.png
image-tools ai face-swap group.jpg --reference face.jpg --target-face 1 --color-match 0.7

# Inspect the route and its agreement requirements before submitting.
image-tools ai face-swap target.jpg --reference face.jpg --byok --explain
image-tools ai face-swap target.jpg --reference face.jpg --byok --consent --max-cost 0.25 --wait
```

Operation-specific parameters travel as JSON through `--op-params` and are
validated against the operation's capability schema before submission:

```bash
image-tools ai object-removal photo.jpg --mask object.png --op-params '{"grow_px":12,"halo_threshold":40}'
```

An operation with no declared schema rejects `--op-params` rather than ignoring it.

The service evaluates each request and the result before release.
`--sell`, `--host` and `--public` state how you plan to use it. Supply
`--consent`, `--private-ok`, `--terms-ok`, `--away-ok` or `--cost-ok`
only when the requested agreement has been given. A seed of zero is
an explicit seed. Leave `--seed` out to let the server choose.

For an attended clean-host install proof, run
`IMAGE_TOOLS_ALLOW_MODEL_DOWNLOADS=1 make model-install-e2e` from the scenario
directory; it loops enabled weight-backed models through `models install --wait`
and resumes safely on already-installed models.

### Conditioning flags (`--lora` / `--controlnet` / `--ip-adapter`)

The generative `ai` submit verbs (`generate`, `img2img`) accept a
**repeatable** conditioning flag per adapter kind (the same flags feed the
read-only `--explain` dry run on those verbs), building a typed, ordered
adapter stack (see
[`adapter-registry.md`](adapter-registry.md)). The first colon-delimited field
is always the adapter id; a trailing numeric field is the scale; a trailing
non-numeric field is the conditioning/reference image blob key:

| Flag | Spec form |
|---|---|
| `--lora` | `id[:scale]` |
| `--controlnet` | `id[:scale[:conditioning_image_key]]` |
| `--ip-adapter` | `id[:scale]:reference_image_key` |

The resolver validates each adapter against the chosen model's architecture
(compatible + enabled + installed + Ready), orders the stack
LoRA → ControlNet → IP-Adapter, clamps each scale to the adapter's range, and
elevates the op's consent weight to `max(op, adapters...)`. It fails closed on
an incompatible / disabled / not-installed / not-Ready adapter or a missing
required reference image. Add `--explain` to print which model/technique would
run and the resolved adapter stack without submitting.

```bash
image-tools ai generate --model sd-1.5 --prompt "a serene mountain lake" --lora lcm-lora-sdv1-5:1.0 --wait --out lake.png
image-tools ai generate --model sd-1.5 --prompt "a stone castle" --controlnet controlnet-canny-sd15:1.0:"$control_image_key" --explain
```

### Cloud routing: wait budget and spend caps

Image Tools is local first. For `ai edit`, `ai img2img` and `ai generate` the
cloud (AI Gateway / OpenRouter) is used in three cases, always inside a spend
cap:

1. The host has no usable GPU, so the best local answer is a weak CPU model: the
   job goes to the cloud instead.
2. The job waited for local admission (queue, host capacity, or a model being
   prepared) longer than its wait budget and has not started running: its local
   admission is cancelled and it is re-routed once. A job that is already
   running is never moved, so it never runs or bills twice.
3. You asked for it (`--byok`, `--role`, `--model openrouter-image`).

| Flag | Meaning |
|---|---|
| `--max-wait <dur>` | Longest local wait before the re-route, for example `90s` or `10m`. `0` waits locally without limit. Default: the deployment's `IMAGE_TOOLS_CLOUD_WAIT_BUDGET` (10m). |
| `--max-cost <usd>` | Per-job cloud spend cap, for example `0.25`. `0` allows no cloud spend for this job. Default: `IMAGE_TOOLS_CLOUD_MAX_JOB_USD` ($0.25). |
| `--fallback-policy local_only` | Never use the cloud for this job. `--require-gpu`, `--force-cpu`, an explicit local `--model` and conditioning adapters also keep it local. |
| `--edit-style identity\|stylized` | Steers the cloud role for edits (below). Default: detected from the prompt. |
| `--no-preserve-identity` | Send an `edit` instruction exactly as written (below). |

The rolling daily cap ($3, `IMAGE_TOOLS_CLOUD_MAX_DAILY_USD`) belongs to the
deployment and cannot be set per request. Both caps are read from recorded
`cost_usd` in the job history; a refusal at submit is HTTP 402 and queues
nothing, and a cap that has filled by the time a re-route or the cloud call
would happen leaves the job waiting locally.

**Which role.** A role you pass wins. Generation uses `image.generate.quality`
under `--quality-policy quality`, otherwise `image.generate.default`. Edits use
`image.edit.identity` (Gemini, keeps the subject recognisable) unless the prompt
restyles the image (anime, manga, cartoon, illustration, cel-shaded, watercolor,
painting, sketch, line art, pixel art, vector, 3D render, "in the style of"),
which uses `image.edit.default` (Seedream). `--edit-style` overrides the
detection; with no signal the identity role is used.

**When the cloud refuses.** A job the policy re-routed to the cloud goes back to
exactly its original local route, instead of failing, if the cloud refuses it
before any billing (out of credits, bad credentials, provider unreachable, rate
limited) or the caps fill before the call. Its meta then reads
`route_choice=local`, `route_reason=cloud_unavailable_fell_back_local`,
`route_cloud_refusal` (the provider's error) and `route_cloud_refused_at`.
The refusal also pauses automatic cloud routing for 30 minutes
(`IMAGE_TOOLS_CLOUD_COOLDOWN`), so other waiting jobs stay local rather than
meeting the same refusal. A job you sent to the cloud yourself (`--byok`, `--role`)
is not held back and gets the honest error. A failure that may have been billed
is never retried locally.

**Where a job ran.** `image-tools jobs get <id>` shows these in the result meta:
`route_choice` (`local` or `cloud`), `route_reason` (`no_usable_gpu`,
`no_local_model`, `wait_budget_exceeded`, `caller_requested_cloud`),
`route_rerouted`, `route_waited_seconds`, `route_local_model` and
`route_local_tier` (what it would have run on), `route_role`, `route_max_cost_usd`,
`route_estimated_cost_usd`, `route_daily_cap_usd`, and the backend's `cost_usd`.
A local job with the fallback available reports `route_fallback=armed`. A failed
job keeps the `route_*` keys.

**Identity preservation.** `ai edit` appends one sentence asking the model to keep
the subject's exact pose, face and markings (and, unless the instruction restyles
the image, its colors), unless your prompt already says so. The prompt the
backend received is always in the meta as `effective_prompt` (with
`prompt_original` and `identity_preservation` = `applied`, `already_present` or
`off`). `--no-preserve-identity` sends the instruction verbatim.

```bash
# Re-route to the cloud if local capacity is not free within 90 seconds, spending at most $0.20
image-tools ai edit in.png --prompt "put a small knitted hat on it" --max-wait 90s --max-cost 0.20 --wait --out edited.png
# Stay local no matter what
image-tools ai edit in.png --prompt "put a small knitted hat on it" --fallback-policy local_only --wait --out edited.png
```

### OpenRouter role selection (`--role`)

The `ai generate`, `img2img` and `edit` verbs accept `--role <role>` to route the
request through the gateway with a specific role from
`resources/openrouter/model-policy.json`. The role selects the upstream model and
its policy: `image.generate.default` is an illustration model (Seedream),
`image.generate.quality` a premium one, `image.edit.default` a reference-capable
edit model, and `image.vector.default` / `image.generate.logo` emit flat SVG.

A named role expresses gateway intent, so when the cloud tier is permitted
(`--byok` or `--fallback-policy cloud_allowed`) the gateway model ranks first
under every quality policy. Without that permission the role is ignored and a
warning says so. `--explain` forwards `--role`, `--quality-policy` and
`--fallback-policy`, so the dry run matches the real submit.

Vector roles return SVG. When `--out` names another format, the CLI writes the
file with the correct extension (for example `mark.png` becomes `mark.svg`) and
reports the path it wrote.

```bash
image-tools ai generate --role image.generate.default --byok --prompt "a finished app icon: a constellation lyre on a dark navy tile" --wait --out concept.png
image-tools ai generate --role image.vector.default --byok --prompt "eagle line art" --explain
image-tools ai edit in.png --role image.edit.identity --byok --prompt "remove the shadow" --wait --out edited.png
```

## Scenario commands — `models` (registry read + enable/disable)

Inspect the declarative model registry and toggle which models are
enabled. The seed catalog is read-only; enable/disable writes a SQLite
overlay.

### `image-tools models list [--operation <op>]`

List model registry entries, optionally filtered to one operation. Calls
`ModelsService/ListModels`.

```bash
image-tools models list
image-tools models list --operation upscale
```

### `image-tools models get <id>`

Get one model entry by id. Calls `ModelsService/GetModel`.

```bash
image-tools models get sd-1.5
```

### `image-tools models operations`

List the registry operation vocabulary. Calls
`ModelsService/ListOperations`.

```bash
image-tools models operations
```

### `image-tools models select <operation> [--override <id>]`

Preview which enabled model would run for an operation on this host
(honoring the per-op default and any override) without executing. Calls
`ModelsService/SelectModel` and surfaces the hardware-fit reason +
warnings.

```bash
image-tools models select upscale
image-tools models select upscale --override real-esrgan
```

### `image-tools models enable <id> [--disable] [--reason <why>] [--pin]`

Enable (default) or disable (`--disable`) a model as an **override** over the seed.
Calls `ModelsService/SetModelEnabled`. The override records who set it (from
`IMAGE_TOOLS_ACTOR`, `AI_AGENT` or `USER`), when, and `--reason`. Without `--pin`
a later change of the seed's flag supersedes it at the next boot; `--pin` keeps it
and requires a reason. Uses the **mutation contract**. See
[Enabled-state overrides](model-registry.md#enabled-state-overrides).

```bash
image-tools models enable real-esrgan
image-tools models enable real-esrgan --disable
image-tools models enable restoreformer-plus-plus --disable --pin --reason "judge flagged skin artifacts"
```

### `image-tools models reset <id>`

Drop a model's override so it follows the seed again (`ModelsService/ClearModelOverride`;
`not_found` when it has none). Uses the **mutation contract**.

### `image-tools models blocklist`

List restricted models: license gates (normal local use allowed; only the
listed monetized, hosted or redistributed uses refused) and exclusions (kept
out of the catalog for a safety, technical or hardware-fit reason). Calls
`ModelsService/ListBlocklist`.

```bash
image-tools models blocklist
```

### `image-tools models doctor`

Diagnose catalog installability and policy integrity. Calls
`ModelsService/DoctorCatalog` and exits non-zero when enabled seed models lack
direct installable assets, an operation has no installable enabled model, or
commercial/checksum policy is incoherent.

```bash
image-tools models doctor
image-tools models doctor --json
```

### `image-tools models storage [--receipts N]`

Show model-weight storage. Calls `ModelsService/GetModelStorage`: free bytes,
headroom above the shared disk floor, mode, the adaptive idle threshold, every
installed weight-backed model in offload order (bytes, idle time and its basis,
re-acquisition estimate, protections, selection) and recent offload receipts.

```bash
image-tools models storage
image-tools models storage --json
```

### `image-tools models offload [--model <id>]... [--need-bytes N] [--apply]`

Dry-run the adaptive offload (default) or apply it. Calls
`ModelsService/OffloadModels`. `--model` (repeatable or comma-separated)
targets named models, bypassing the idle threshold but never a protection.
`--apply` removes the selection and prints one receipt per attempt. There is no scheduled removal.
Reinstall a removed model explicitly or allow acquisition on an eligible job.

```bash
image-tools models offload
image-tools models offload --model dncnn --apply
```

### `image-tools models keep <id> [--reason <text>] [--unkeep]` / `image-tools models unkeep <id>`

Pin a model so offload never removes its weights, or remove the pin. Calls
`ModelsService/SetModelKeep`.

```bash
image-tools models keep sd-1.5 --reason "showcase renders"
image-tools models unkeep sd-1.5
```

### `image-tools models inspect <source>`

Dry-run preview of a bring-your-own import source without installing. Calls
`ModelsService/InspectModelSource`. `<source>` is a Hugging Face repo id (gold
path), a direct URL, or a local path. Reports the detected layout (single-file
checkpoint vs diffusers repo), the **inferred architecture** with confidence +
evidence, license, NSFW flag, size, the ops the import would offer, and a
proposed id. Installs nothing. See [`model-registry.md`](model-registry.md#self-serve-import-bring-your-own-model).

```bash
image-tools models inspect runwayml/stable-diffusion-v1-5
image-tools models inspect ./my-finetune.safetensors --json
```

### `image-tools models import <source> [--architecture <arch>] [--id <id>] [--name <name>] [--operation <op>] [--attest-commercial-rights]`

Register and install an imported model add-only at local tier. Calls
`ModelsService/ImportModel`. A diffusers repo finds its adapter from its pipeline
class and offers that family's operations; `--architecture` is needed only when
inference returned no confidence (never guessed silently). The entry is enabled
and graded `untested`, carries a `user-imported` provenance label, and a repo
whose pipeline class has no adapter is refused with the missing piece named.
`--attest-commercial-rights` is optional: without it the model runs locally and
hosted, monetized and redistributed use stays refused. Uses the
**mutation contract**. `models inspect <source>` is the dry run and prints the
adapter found and any `needs:` lines.

```bash
image-tools models import runwayml/stable-diffusion-v1-5
image-tools models import ./my-finetune.safetensors --architecture sdxl --attest-commercial-rights
```

## Scenario commands — `adapters` (conditioning-adapter catalog)

Inspect and manage the conditioning-adapter catalog (LoRA / ControlNet /
IP-Adapter) — the sibling of `models`. The seed catalog is read-only;
enable/disable and install write a SQLite overlay. Every adapter ships
`Ready=false` until an attended GPU run proves it (see
[`adapter-registry.md`](adapter-registry.md) and
[`../internal/TESTING.md`](../internal/TESTING.md)).

### `image-tools adapters list [--kind <k>] [--architecture <arch>]`

List adapter catalog entries, optionally filtered by kind or architecture.
Calls `AdaptersService/ListAdapters`. Each row shows kind, architecture,
weight, and effective enabled / Ready / install state.

```bash
image-tools adapters list
image-tools adapters list --kind controlnet --architecture sd15
```

### `image-tools adapters get <id>`

Get one adapter in detail (scale range, license, pending reason, install
record). Calls `AdaptersService/GetAdapter`.

```bash
image-tools adapters get lcm-lora-sdv1-5
```

### `image-tools adapters compatible [--model <id>] [--architecture <arch>]`

List adapters compatible with a base model (by architecture). Calls
`AdaptersService/ListCompatibleAdapters`.

```bash
image-tools adapters compatible --model sd-1.5
image-tools adapters compatible --architecture sdxl
```

### `image-tools adapters enable <id> [--disable]`

Enable (default) or disable (`--disable`) an adapter, persisting the overlay.
Calls `AdaptersService/SetAdapterEnabled`. Uses the **mutation contract**.

```bash
image-tools adapters enable controlnet-canny-sd15
image-tools adapters enable controlnet-canny-sd15 --disable
```

### `image-tools adapters install <id> [--wait]`

Submit a governed download job for the adapter weights. Calls
`AdaptersService/InstallAdapter`; `--wait` blocks once until the download
finishes. Re-running an installed adapter returns `already_installed`.

```bash
image-tools adapters install lcm-lora-sdv1-5 --wait
```

### `image-tools adapters remove <id>`

Remove installed adapter weights. Calls `AdaptersService/RemoveAdapter`. Uses
the **mutation contract**.

```bash
image-tools adapters remove lcm-lora-sdv1-5
```

### `image-tools adapters inspect <source>`

Dry-run preview of an adapter import source (HF repo id / URL / local path):
inferred kind + architecture (with confidence + evidence), license, size, and a
proposed id. Calls `AdaptersService/InspectAdapterSource`. Installs nothing.

```bash
image-tools adapters inspect h94/IP-Adapter
```

### `image-tools adapters import <source> [--kind <k>] [--architecture <arch>] [--preprocessor <p>] [--id <id>] [--name <name>] [--attest-commercial-rights]`

Register and install a custom adapter add-only at local tier. Calls
`AdaptersService/ImportAdapter`. Confirm `--kind` and `--architecture` when
inspect could not infer them; `--preprocessor` applies to a ControlNet. Carries
a `user-imported` provenance label with the same `--attest-commercial-rights`
gate as model import.

```bash
image-tools adapters import h94/IP-Adapter --kind ip-adapter --architecture sd15
```

### `image-tools adapters import-bundle <path> [--attest-commercial-rights] [--wait] [--receipt <path>] [--json]`

Verify a Model Forge `model-variant-image-adapter-handoff/v1` bundle and import
it through the same add-only flow. The command checks the schema, rights,
kind/architecture, artifact size and SHA-256, and rejects any bundle that claims
`ready: true` before touching the catalog. It writes an immutable
`image-tools.adapter-bundle-import/v1` receipt next to the bundle (or at
`--receipt`) and keeps readiness false until an attended GPU execution proof.

```bash
image-tools adapters import-bundle /path/to/image-adapter-handoff.json --wait
```

### `image-tools adapters attest-readiness --proof <path> --operator <name> [--adapter <id>] [--out <path>] [--json]`

Validate an `image-tools.adapter-execution-proof/v1` file and write an
`image-tools.adapter-readiness-attestation/v1` record. The proof must exit 0,
name a supported architecture, and bind an existing output file by size and
SHA-256. This command never edits the adapter seed and never flips `ready`.

```bash
image-tools adapters attest-readiness --proof ./gpu-e2e-lora-proof.json --operator matthew
```

### `image-tools adapters verify-readiness --seed <path> --adapter <id> --attestation <path> [--json]`

Check that an operator's `ready: true` seed flip is backed by a verified proof
and attestation. It fails closed when the proof bytes, output digest, adapter id,
architecture, or seed state disagree. Use it after the operator makes the flip.

### `image-tools adapters readiness-report --seed <path> --attestations <dir> [--json]`

Audit every `model-forge*` adapter that is `ready: true` and require a valid
attestation. Curated adapters that predate the Model Forge proof pipeline keep
their existing manual-validation story.

### `image-tools adapters doctor`

Catalog integrity check — enabled adapters must declare a concrete fetch
strategy (assets / repo / local_path). Calls `AdaptersService/DoctorCatalog`
and exits non-zero on findings. Uses the **operational contract**.

```bash
image-tools adapters doctor
image-tools adapters doctor --json
```

## Scenario commands — `backends` (AI backend software readiness)

### `image-tools backends doctor`

Diagnose host software availability for registered inference backends and flag
enabled catalog backend families that do not yet have a runtime provider. Calls
`ModelsService/DoctorBackends` and exits non-zero when a local backend is
missing or a catalog-declared backend cannot be probed/executed yet. Hardware
fit remains reported by `models select`.

```bash
image-tools backends doctor
image-tools backends doctor --json
```

## Scenario commands — `ops` deterministic run surface

Each pixel tool has a command generated from its settings. A scalar
control such as `padding_px` becomes `--padding-px`. Its label, unit and
choices provide the command help. The CLI accepts existing parameter files
for composite and parallax scenes.

```bash
image-tools ops list
image-tools ops resize photo.jpg --width 1600 --out hero.webp
image-tools ops screenshot-cleanup shot.png --padding-px 8 --out clean.png
image-tools ops canny photo.jpg --amount 1.4 --out edges.png
```

`--out` chooses the output encoding by extension (`--out result.webp` re-encodes
to WebP for any operation). Repeated parameters take the plural field name, e.g.
`--keep-colors` and `--sizes`.

### `image-tools ops screenshot-cleanup <input>`

Trim the uniform bands a screenshot carries around its subject: window chrome,
the frame a picture was embedded in, and letterbox bars. Parameters:

| Flag | Meaning |
|---|---|
| `--padding-px` | margin kept (or restored) around the detected content |
| `--tolerance` | per-channel match tolerance as a fraction of full scale (default 0.04) |
| `--max-trim-percent` | per-side ceiling (default 0.25, max 0.45); reaching it aborts the trim rather than eating content |

Anything printed **on** the picture (a floating button, a burned-in toolbar) is
not a band; chain the masked `inpaint` operation for that. The seeded
`screenshot-cleanup` Look runs the trim and then upscales the result.

## Scenario commands — `ops` vector bridge (`rasterize`, `vectorize`, `icon-container`)

Three deterministic operations turn a flat mark into every icon target. All three
are pure Go, always available, and reachable from the CLI and the REST edge
(`POST /api/v1/ops/{operation}?output=bytes`).

### `image-tools ops vectorize <input>`

Trace a flat raster mark into a clean SVG: k-means palette (or pinned
`--keep-colors` entries), per-colour masks, boundary tracing, Ramer–Douglas–Peucker
simplification, and one nonzero-winding path per layer. The SVG renders identically
under the pure-Go rasterizer (`fill-rule=evenodd` is avoided because oksvg ignores
it).

```bash
image-tools ops vectorize logo.png --keep-colors '#ffffff' --keep-colors '#22d3ee' --clip-to-largest-rounded-region --inset-px 30 --tolerance-px 0.8 --out logo.svg
```

### `image-tools ops rasterize <input.svg>`

Render an SVG at an exact pixel size. Uses pure-Go oksvg, escalates to headless
Chrome only when the SVG uses a feature oksvg silently drops, and fails by name
when that is unavailable. `--background` flattens the result onto an opaque hex
colour.

```bash
image-tools ops rasterize logo.svg --width 512 --height 512 --out logo-512.png
image-tools ops rasterize logo.svg --width 180 --height 180 --background '#0f172a' --out apple-touch-icon.png
```

### `image-tools ops icon-container <input>`

Pack PNG renders of one SVG or raster into an ICO or ICNS container. Repeatable
`--sizes` sets the exact pixel sizes; ICNS emits both the standard and @2x OSTypes
for 256 and 512.

```bash
image-tools ops icon-container logo.svg --format ico --sizes 16 --sizes 24 --sizes 32 --sizes 48 --sizes 64 --sizes 128 --sizes 256 --out icon.ico
image-tools ops icon-container logo.svg --format icns --sizes 32 --sizes 64 --sizes 128 --sizes 256 --sizes 512 --sizes 1024 --out icon.icns
```

`image-tools ops list` reports the three operations and lists `ico` and `icns` as
encodable formats.

## Scenario commands — `safety` (policy + reviewer feedback)

`safety policy` reports the resolved Responsible-Use policy. The feedback
commands label a reviewer refusal or flag for calibration; they never restore a
deleted output, unblur a sensitive result, or change a stored verdict.

```bash
image-tools safety policy

# The common correction: the reviewer refused something legitimate.
image-tools safety feedback "$job_id" --label legitimate --note "adult subject"
image-tools safety feedback "$job_id" --label confirmed
image-tools safety feedback "$job_id" --label uncertain
# Label one variation of a multi-image job.
image-tools safety feedback "$job_id" --ref out/a.png --label legitimate
image-tools safety unmark "$job_id"

image-tools safety feedback-list --label legitimate --reason sexual_unassessable
image-tools safety feedback-stats --since 2026-11-01T00:00:00Z
image-tools safety corpus --out corpus.jsonl --label legitimate
image-tools safety quarantine --limit 20 --offset 0
```

`safety quarantine` lists refused outputs retained for bounded admin review. The
bytes are never served by the ordinary blob route; use
`GET /api/v1/safety/quarantine/<id>?download=1` (append
`X-Image-Tools-Admin-Token` on a public deployment). The Activity page shows the
same queue with an explicit reveal. Label an entry with
`safety feedback <job> --ref <original_ref> --label legitimate`.

`feedback-stats` reports `false_positives / (false_positives + confirmed)` overall,
by reason code and by reviewer profile. The corpus export is JSON Lines; replay a
candidate calibration with `scripts/safety-corpus-replay.py` (see
[`SECURITY.md`](../internal/SECURITY.md#false-positive-corpus-and-feedback-loop)).



Every scenario command should render through one of three human
contracts. Proto-backed commands should use `cliapp.RenderProtoList`
or `cliapp.RenderProtoMutation`: human consumers see the report, while
`--json` consumers receive the proto JSON response shape.

| Contract | Used by | Structure |
|---|---|---|
| **Operational** | `status`, `health`, `audit`, `validate`, `doctor` | Status → Triage → Next Steps |
| **Data Retrieval** | `list`, `get`, `view`, `search` | Summary → Results → Retrieval Hints |
| **Mutation** | `create`, `update`, `delete`, `start`, `stop` | Result → What Changed → Next Command |

For commands that aggregate multiple API calls or produce a
non-proto report, use the `RunContext` render helpers directly
(`ctx.RenderList`, `ctx.RenderMutation`, or the operational report
helpers).

## Adding a command

Follow [the tool contract](../internal/CAPABILITY-MANIFEST.md) for a new
operation. For a general command, declare the public operation on the API,
edit the group in [commands.json](../../cli/commands.json) and bind its
handler in `cli/domains`. Test it using the published argument schema and
a local test server. Run `make capability-gen` and `make endpoints`.

## Command structure principles

- **Subcommand groups** (`jobs list`, `models get`) over flat
  verbs (`list-jobs`, `get-model`). Discoverability via `--help`
  is the goal.
- **Positional for required, flags for optional.** `models get <id>`
  not `models get --id <id>`.
- **One command per API endpoint.** If you find yourself making two
  endpoint calls, the API is missing a use-case.
- **Error messages must be actionable.** "API unreachable" is bad;
  "API unreachable at http://localhost:15001 — try `--auto-start` or
  `vrooli scenario start image-tools`" is good.

## Cross-references

- [`api-endpoints.md`](api-endpoints.md) — API endpoints these commands mirror
- [`configuration.md`](configuration.md) — env vars and config-file precedence
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for "API unreachable", auth, stale binary
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#inside-the-cli-thin-wrapper-domain-organized) — CLI architecture


### Prepared-layer parallax

`ops composite` and `ops parallax` accept `--params-file` (typed OpParams JSON)
and repeated `--plate` paths matching the declared layer order. Parallax also
requires a stable `--operation-id`. It submits once to the existing job owner,
prints the job identity, waits once and verifies/downloads a lossless PNG-sequence
ZIP to `--out`. Retry the same operation id after an uncertain outcome; different
inputs are rejected. `jobs get`, `jobs wait`, `jobs cancel` and `jobs download`
operate on that same durable job. See [Layered photography](layered-photography.md)
for preparation, camera limits, missing-coverage checks and scope.

### Photo collections, tags, and people/pets

The `library` domain operates on the same owner-scoped photo collection API as
the browser. It supports collection/folder setup, asset search, saved searches,
static albums, import repair queue reads, user-tag maintenance, and manual
person/pet groups and assignments. Photo IDs can be assigned to a named group
without model recognition. Face and pet detection have separate opt-in
commands that create reviewable regions. Naming remains a manual decision.

Folder import compares the source first and uploads selected, supported
files only. The comparison records unsupported and excluded paths. Supported
video containers include MP4, MOV and WebM. The server probes these with
FFprobe. See [Photo library](library.md) for storage, backup and recovery
instructions.

```bash
image-tools library list
image-tools library audit "$library_id" --limit 100
image-tools library assets "$library_id" --q "garden" --state active --favorite true --review-state keep --min-rating 4 --limit 50
image-tools library assets "$library_id" --min-width 1920 --max-height 1600 --format jpeg --media-type image/jpeg --orientation-state known
image-tools library assets "$library_id" --state trash --limit 50
image-tools library trash-batch "$library_id" --asset-ids "$id_1","$id_2"
image-tools library restore-batch "$library_id" --asset-ids "$id_1","$id_2"
image-tools library export "$library_id" --asset-ids "$id_1","$id_2" --out selected-photos.zip
image-tools library data-export-snapshot "$library_id"
image-tools library data-export-snapshots "$library_id" --limit 100
image-tools library data-export-show "$library_id" "$snapshot_id"
image-tools library data-export-items "$library_id" "$snapshot_id" --limit 100
image-tools library data-export-download "$library_id" "$snapshot_id" --out photo-export
# Resume an interrupted download into its matching incomplete directory:
image-tools library data-export-download "$library_id" "$snapshot_id" --out photo-export --resume true
image-tools library data-export-delete "$library_id" "$snapshot_id"
image-tools library configuration-export "$library_id" --out collection-config.json
image-tools library configuration-import "$library_id" --config collection-config.json
# Apply exported face/pet opt-in states only with this explicit choice:
image-tools library configuration-import "$library_id" --config collection-config.json --apply-detection-policies true
image-tools library folders "$library_id"
image-tools library folder-archive "$library_id" "$folder_id"
image-tools library folder-restore "$library_id" "$folder_id"
image-tools library folder-locations "$library_id" "$folder_id" --limit 100
image-tools library folder-import "$library_id" "$folder_id" /path/to/photos
image-tools library folder-import "$library_id" "$folder_id" /path/to/photos --resume-run "$run_id"
image-tools library folder-reconcile "$library_id" "$folder_id" /path/to/photos
image-tools library folder-reconciliations "$library_id" "$folder_id" --limit 100
image-tools library folder-reconciliation-items "$library_id" "$folder_id" "$reconciliation_run_id" --limit 100
image-tools library folder-relink "$library_id" "$folder_id" /path/to/photos "$from_relative_path" "$to_relative_path"
image-tools library update "$library_id" --name "Family archive" --timezone America/New_York --default-metadata-policy descriptive
image-tools library summary "$library_id"
image-tools library analysis "$library_id"
image-tools library analysis-control "$library_id" pause
image-tools library analysis-control "$library_id" resume
image-tools library analysis-control "$library_id" retry
image-tools library thumbnail-cache-status "$library_id"
image-tools library searches "$library_id"
image-tools library search-create "$library_id" --label "Large JPEGs" --query "garden" --sort newest --review-filters '{"favorite":true}' --structural-filters '{"min_width":1920,"format":"jpeg","media_type":"image/jpeg","orientation_state":"known"}'
image-tools library search-delete "$library_id" "$search_id"
image-tools library albums "$library_id"
image-tools library album-create "$library_id" --label "Summer 2026"
image-tools library album-add "$library_id" "$album_id" --asset-ids "$id_1","$id_2"
image-tools library album-assets "$library_id" "$album_id" --sort oldest --limit 50
image-tools library album-remove "$library_id" "$album_id" --asset-ids "$id_1"
image-tools library album-delete "$library_id" "$album_id"
image-tools library tags "$library_id" "$asset_id"
image-tools library tag-catalog "$library_id" --q "family" --limit 50
image-tools library tags-add "$library_id" --asset-ids "$id_1","$id_2" --label "family"
image-tools library tags-remove-all "$library_id" --label "old-event"
image-tools library tags-restore-all "$library_id" --label "old-event"
image-tools library tags-rename "$library_id" --old-label "family" --new-label "relatives"
image-tools library subjects "$library_id"
image-tools library subject-create "$library_id" --kind person --label "Alex"
image-tools library subject-merge "$library_id" "$source_subject_id" --target-subject-id "$target_subject_id"
image-tools library subject-split "$library_id" "$source_subject_id" --label "Alex at the beach" --asset-ids "$id_1","$id_2"
image-tools library subject-assign "$library_id" "$asset_id" "$subject_id"
image-tools library subject-assets "$library_id" "$subject_id" --limit 50
image-tools library categories "$library_id" "$asset_id"
image-tools library review "$library_id" "$asset_id"
image-tools library review-save "$library_id" "$asset_id" --rating 5 --favorite true --state keep --note "print candidate"
image-tools library review-batch "$library_id" --asset-ids "$id_1","$id_2" --rating 5 --favorite true --state keep --note "print candidate"
image-tools library category-suggest "$library_id" "$asset_id" --operation-id "$uuid"
image-tools library category-review "$library_id" "$asset_id" "$suggestion_id" --state accepted
image-tools library category-override "$library_id" "$asset_id"
image-tools library category-override-set "$library_id" "$asset_id" --categories documents,nature
# restore model suggestions
image-tools library category-override-clear "$library_id" "$asset_id"
image-tools library category-override-batch-set "$library_id" --asset-ids "$id_1","$id_2" --categories people,nature
image-tools library category-override-batch-clear "$library_id" --asset-ids "$id_1","$id_2"
image-tools library face-policy "$library_id"
image-tools library face-policy-set "$library_id" --enabled true
image-tools library face-detect "$library_id" "$asset_id"
image-tools library faces "$library_id" "$asset_id"
image-tools library face-assign "$library_id" "$asset_id" "$face_id" "$subject_id"
image-tools library face-unassign "$library_id" "$asset_id" "$face_id"
image-tools library pet-policy "$library_id"
image-tools library pet-policy-set "$library_id" --enabled true
image-tools library pet-detect "$library_id" "$asset_id"
image-tools library pets "$library_id" "$asset_id"
image-tools library pet-assign "$library_id" "$asset_id" "$detection_id" "$subject_id"
image-tools library pet-unassign "$library_id" "$asset_id" "$detection_id"
```

Use [portable library transfer](library-portability.md) to move originals and
catalog relationships between collections. The snapshot includes Private and
Trash. Keep the downloaded package and reports private. Delete a saved
inventory with `data-export-delete`. Local packages, catalog assets and original
files remain available. For a small selection use `export` to download a ZIP.

`data-import-preview` checks originals and compares catalog records without
changing the destination. `data-import-apply` accepts a complete preview, folder
mapping and explicit choices for review and category conflicts. The preview
must include the package fingerprint. If an older report lacks one, rerun
`data-import-preview` on the unchanged package. The stored run and its new
lease must agree with the selected library, folder, mappings, package,
inventory counts and conflict choices before any original is transferred.
To resume,
pass the saved `--run-id` and a fresh report path. Inspect progress with
`data-import-runs`, `data-import-status`, `data-import-assets` and
`data-import-records`. Cancelling with `data-import-cancel` leaves committed
changes in place. A cancelled run cannot resume.

Batch tag and subject operations accept 1–200 comma-separated asset IDs. Subject
merge and split use the library's same-kind and collection ownership checks;
split moves photo and linked face/pet region assignments atomically. The API
validates collection ownership and retains the existing reversible tag
removal and manual-assignment semantics. `tags-remove-all` soft-removes user
assignments for one exact normalized label across a collection; `tags-restore-all`
restores those assignments. Both are audited, and model-derived assignments
are left intact. `tag-catalog` pages collection labels with separate active,
recoverable, and model-review counts, and supports a label substring filter.
To hide all suggested categories for an asset, pass an empty string to the category override with `--categories ""`. Clearing the override restores the suggestions.

Category suggestions can be generated with the shared local-only tagging job path, queried, and accepted or rejected.
The API resolves the stored photo reference from the owned asset; callers do
not supply a blob reference. An optional operation ID makes a retry refer to
the same durable job.
Folder archive/restore retains library path metadata; it does not grant the
scenario access to a host folder. `folder-import` scans a directory selected on
the CLI host, applies the configured recursion/depth, include/exclude, and
hierarchy rules, hashes files, then uploads through a durable import run. The
absolute local path is not sent to the API. Import candidates include regular
files only; reconciliation aborts on a symlink and records other non-regular
entries as unsupported. `--resume-run <run-id>` opts into resuming an incomplete run: the CLI
uses that run's saved folder settings, verifies the complete reselected
manifest in bounded batches before reacquiring its lease, then uploads only
pending or failed paths. Successfully imported and skipped paths are retained.
The CLI checks each upload receipt against the destination library, original
size and digest. A partial import prints the counts and exits nonzero if any
file failed. Record the run ID and retry with `--resume-run` after resolving
the error. Unsupported formats and files excluded by the folder settings
are skips. A run with only skips and successes exits successfully.
If automatic category suggestions are enabled in the saved folder settings,
the CLI runs the existing local category job after each successful non-duplicate
upload and saves verified suggestions. Category failures leave the photo import
successful and are recorded for retry. Resuming an incomplete run also retries
pending or failed category tasks for paths already imported; resuming a
completed run can retry its pending category tasks without reuploading photos.
Before a new folder import or an incomplete import resume, the CLI also records
a separate owner-scoped folder reconciliation report. It enumerates the full
explicit local root before creating the report, records regular files rejected
by recursion/depth, include/exclude, or accepted-format settings, and classifies
unrecognized file formats as unsupported. A symlink aborts enumeration before
a report starts; other non-regular entries are recorded as unsupported. The
report sends relative paths, modification times, sizes, and bounded-file
SHA-256 fingerprints only; it never sends the
absolute source path or photo bytes. It completes only after all observed rows
are saved, so missing paths are calculated only from a complete scan. An
explicit empty directory can produce a completed zero-item report. If the
explicit root is missing, denied, or inaccessible before enumeration, the CLI
records a path-free unavailable history outcome with a fixed reason code and
no scan items. It never marks catalog paths missing in that case. User
cancellation and unrelated scan failures do not create an unavailable report.
A completed import retry used only for category suggestions skips this automatic reconciliation; run
`folder-reconcile` to request a fresh scan explicitly.
`folder-reconcile` performs the same metadata-only scan without importing.
`folder-reconciliations` and `folder-reconciliation-items` page through the
durable history and path outcomes with `--limit` and the returned opaque
`--cursor`. Folder `--settings` JSON accepts `metadata_policy` values `none`,
`basic`, or `descriptive`: `basic` extracts the EXIF camera allowlist, while
`descriptive` also extracts allowlisted IPTC-IIM/XMP titles, captions,
headlines, and keywords. New folders inherit the library default. Legacy snapshots retain their previous policy. Changing settings leaves already imported photos intact. Catalog
metadata retains schema, policy, parser version, and field source provenance.
The descriptive policy excludes GPS, creator/contact fields, person/location
fields, serials, unknown tags, and raw metadata packets; authored title,
caption, headline, or keyword text may still contain personal details.
`folder-relink` is an explicit owner confirmation for one previously identified
move or rename candidate. It reads only the selected destination file beneath
the supplied local source directory, computes its SHA-256, size, and
modification time, then sends those values and the two relative paths to the
library API. The API relinks metadata only: it does not verify that the old
path disappeared, and it does not move or delete photo bytes.

The [library guide](library.md) explains background work, original storage,
backup and recovery. `library summary` gives current counts and original bytes.
`library analysis` breaks down pending, running, completed, failed and disabled
work by analyzer version. `analysis-control pause` stops new claims. An active
item may finish. Use `resume` to continue and `retry` after addressing failures,
such as a missing local model. `thumbnail-cache-status` shows the latest
storage retention measurement.

`library update` changes the collection name, IANA capture timezone or
`--default-metadata-policy none|basic|descriptive`. New collections default to
`basic`. Existing folders retain their own saved policy. A timezone change
applies to future date extraction. Omit any flag to keep the current value.

The `assets`, `album-assets`, and `subject-assets` commands accept `--min-width`,
`--max-width`, `--min-height`, and `--max-height` in oriented display pixels,
exact `--format` and `--media-type` values, and `--orientation-state known|unknown`.
Use the value `unknown` for a blank format or MIME type. These filters are part
of the page cursor contract; restarting with changed filters requires a fresh
cursor.
Face
detection and face/pet region review use the same per-collection settings and
owner-checked API routes as the browser. Disabling a detection setting clears
the collection's stored regions and manual region assignments. Region names are
manual assignments; they do not imply automatic identity matching.
