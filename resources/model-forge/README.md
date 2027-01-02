# Model Forge

Model Forge is the control plane for **transforming** local models: quantize,
train a LoRA/QLoRA adapter, apply training-free behavior steering
(abliteration/ARA), merge, export, or distill. It owns the recipe vocabulary,
rights-pinned dataset manifests, deterministic plans, a durable job ledger,
held-out promotion gates, and model cards.

It does **not** own inference, routing, model stores, capacity admission policy,
or a trainer binary. Those stay with their existing owners; `jobs run --admit`
uses the capacity owner's supported CLI rather than reimplementing it.

## Why this exists

The repository already had strong inference policy (`ai-provider-go`,
`ai-gateway`), a strong image model/adapter lifecycle (`image-tools`), and a
detailed but inert transformation contract inside
`resources/ollama/cli/internal/variantjobs`. Model Forge is the reusable,
engine-neutral execution surface that contract was missing. It is deliberately
modality-neutral: text, image, audio, and future owners can use the same
plan/ledger/gate/report shape without sharing a model payload schema.

## Boundaries

| Concern | Owner |
|---|---|
| Recipe vocabulary, plans, lineage, jobs, gates, model cards | `packages/modelvariant` + this resource |
| Training/transform engine binaries | Pinned external tools (`MODEL_FORGE_*` env vars) |
| Inference and role policy | `ollama`, `llama-cpp-server`, `ollaya`, image/audio resources |
| Cross-provider routing | `ai-gateway` |
| Host RAM/CPU/VRAM/disk admission | `packages/capacity` |
| Rights evaluation and business context | `packages/ai-provider-go/policy` (owners project `RightsPin` into it) |
| Retention and reclamation | Storage Manager + the owning resource |

## Storage

Model Forge declares every path it writes in `resource.json`:
`ledger`, `artifacts`, `catalog`, `datasets`, `adapters`, `experiments`,
`leases`, `workers`, `assignments`, `work`, `models`, `toolchain`, and
`qualification`. New plan outputs belong under
`<data>/artifacts/<job-id>`; the base-model input cache is
`<data>/models`; the pinned engine environment is `<data>/toolchain`.

```bash
resource-model-forge storage audit
resource-model-forge storage prune           # preview
resource-model-forge storage prune --confirm # remove .merged / .f16.gguf / smoke-*
```

`storage audit` flags any undeclared top-level path. `storage prune` removes
only known regenerable intermediates and writes a receipt. Durable evidence
stays in `ledger`, `catalog`, `datasets`, `artifacts`, and `qualification`.
See [`docs/STORAGE.md`](docs/STORAGE.md).

## Quickstart

```bash
# Inspect the reviewed recipes
resource-model-forge recipes list
resource-model-forge recipes show lora-sft

# Normalize git history, Agent Manager runs, or documents into canonical rows
resource-model-forge datasets ingest --spec ingest-spec.json --build

# Build a rights-pinned dataset with deterministic splits and scrubbing
resource-model-forge datasets build --spec dataset-spec.json
resource-model-forge datasets validate --file out/dataset.json
resource-model-forge datasets verify --file out/dataset.json
resource-model-forge datasets pin --file out/dataset.json --split train

# Build and explain a deterministic plan
resource-model-forge plans create --input plan-input.json --out plan.json
resource-model-forge plans explain --file plan.json --strict

# Run the durable ledger. admit-check says what the host would admit and whether
# it has room now; the CLI refuses to execute an unadmitted plan.
resource-model-forge jobs create --plan plan.json
resource-model-forge jobs admit-check --id job-1 --run-estimate 45m
resource-model-forge jobs transition --id job-1 --to admitted --reason "capacity granted"
resource-model-forge jobs run --id job-1 --dry-run
resource-model-forge jobs run --id job-1 --verify-digests
# Or let the job acquire exact, non-reclaiming leases itself:
resource-model-forge jobs run --id job-1 --admit --verify-digests

# Run when the machine has room: queue the job on the host instead of running it now
resource-model-forge jobs run --id job-1 --defer --run-estimate 45m

# For an English rewrite suite, use --input-field text --grader rewrite_v2. Older pinned suites retain rewrite_v1.
# rewrite_v2 screens for changed wording, retained anchors and vocabulary, filler, menu paths,
# emphasized labels, links and privacy/consent statements. It cannot confirm factual accuracy
# or preference. Keep human review.
# Generate a held-out suite from the built dataset, then evaluate
resource-model-forge evaluation suite from-dataset --dataset out/dataset.json \
  --split heldout --id coding-heldout --grader contains --out suite.json
resource-model-forge evaluation suite digest --file suite.json
resource-model-forge evaluation run --suite suite.json --job job-1 \
  --base-url http://127.0.0.1:11434 --base-model base:latest \
  --candidate-url http://127.0.0.1:11434 --candidate-model candidate:latest \
  --base-digest <hex> --candidate-digest <hex> --out evaluation.json
resource-model-forge jobs evaluate --id job-1 --result evaluation.json --promote
resource-model-forge variants promote --job job-1
resource-model-forge variants current --role code.local

# Compare techniques on the same base and held-out suite
resource-model-forge experiments create --job job-1 --description "LoRA vs abliterate"
resource-model-forge experiments add-arm --id exp-workflow-1 --job job-2
resource-model-forge experiments compare --id exp-workflow-1
resource-model-forge experiments promote --id exp-workflow-1

# Resume an interrupted run from its newest checkpoint
resource-model-forge jobs resume --id job-lora --admit
# Pin the exact trainer/quantizer executables and write a host receipt
resource-model-forge plans pin-tools --file plan.json --out plan.pinned.json
# Progress and logs for a running job
resource-model-forge jobs watch --id job-lora --follow
resource-model-forge jobs logs --id job-lora --tail 100
# Per-case evidence for a comparison
resource-model-forge studio drilldown --id exp-workflow-1
# Heuristic training envelope
resource-model-forge plans estimate-capacity --file plan.json
# Read-only operator dashboard
resource-model-forge studio report --format html --out model-studio.html
# Interactive operator surface (scenario; delegates to this CLI)
#   vrooli scenario start model-studio
#   model-studio report
# Owner-specific candidates: llama.cpp, Ollama, or AI Gateway
resource-model-forge variants serve-plan --role code.local --target llama-cpp --policy /path/to/model-policy.json --out /path/to/serving-plan
resource-model-forge variants serve-plan --role code.local --target ollama --policy /path/to/resources/ollama/model-policy.json --model-id model-forge/code-local:lora-7 --out /path/to/serving-plan
resource-model-forge variants serve-plan --role code.local --target ai-gateway --policy /path/to/inference-role-catalog.json --gateway-role chat.default --provider ollama --resource-role code.local --resource-policy /path/to/resources/ollama/model-policy.json --out /path/to/serving-plan
resource-model-forge variants serve-plan --role chat.local.model-forge --target ollama --policy /path/to/resources/ollama/model-policy.json --model-id model-forge-code-local:ablit-s05-f16f --base-model qwen3:1.7b --family qwen2 --capabilities generate,chat --required-capabilities generate,chat --classification behavioral_restrictions --obligations "Retain base notices; Retain dataset lineage" --create-role --out /path/to/serving-plan
# Keep the Ollama acceleration claim step in sync with the policy
resource-model-forge variants serve-plan --role chat.local.model-forge-q4 --target ollama --policy /path/to/resources/ollama/model-policy.json --resource-manifest /path/to/resources/ollama/resource.json --sync-acceleration --vram-gb 2 --model-id model-forge-code-local:ablit-s05-q4k --create-role --out /path/to/serving-plan
resource-model-forge variants serve-verify --plan /path/to/serving-plan/serving-plan.json
resource-model-forge variants serve-apply --plan /path/to/serving-plan/serving-plan.json
resource-model-forge variants serve-rollback --plan /path/to/serving-plan/serving-plan.json

# Preservation recipes attach artifact parity before the gate.
resource-model-forge jobs evaluate --id job-export-s05-f16f \
  --result /path/to/eval.json \
  --fidelity /path/to/export-fidelity.json --promote
# Quantized artifacts are checked against their immediate F16 source.
"$RESOURCE_DATA_DIR/toolchain/venv/bin/verify-gguf" \
  --source /path/to/source-f16.gguf --gguf /path/to/model-q4.gguf \
  --out /path/to/export-fidelity.json --allow-quantized
# High-quality commit-subject dataset (imperative, non-progress subjects only)
python resources/model-forge/tools/build_commit_dataset.py --repo . \
  --out "$RESOURCE_DATA_DIR/work/commit-quality-rows.jsonl" \
  --limit 20000 --max-per-area 400 --max-per-verb 120 --imperative-only
# Text adapter inspection and target-specific materialization
resource-model-forge adapters list
resource-model-forge adapters check --id job-1 --target ollama
resource-model-forge adapters materialize --id job-1 --target ollama \
  --base-model qwen3:1.7b --out /path/to/adapter-recipe
# Image LoRA handoff to image-tools (owner imports and proves readiness)
resource-model-forge variants adapter-manifest --role image.character --architecture sd15 --out /path/to/handoff

# Register a worker, dispatch a job, and release the assignment
resource-model-forge workers register --id gpu-1 --platform linux/amd64 --gpu-count 1 --slots 1
resource-model-forge workers dispatch --job job-1 --worker gpu-1
resource-model-forge workers assignments
resource-model-forge workers release --job job-1
# HTTP coordinator + remote agent + capability scheduling
resource-model-forge workers serve --addr 127.0.0.1:18099 --token "$TOKEN"
resource-model-forge workers schedule --job job-1 \
  --coordinator http://127.0.0.1:18099 --token "$TOKEN" \
  --require-label linux --require-label model-forge --min-gpu 1
resource-model-forge workers join --coordinator http://127.0.0.1:18099 \
  --token "$TOKEN" --id gpu-1 --label linux --label model-forge \
  --gpu-count 1 --slots 1 --once --admit --allow-reclaim
# A worker with its own data root: fetch plan/inputs by digest, then return the artifact
resource-model-forge workers join --coordinator http://127.0.0.1:18099 \
  --token "$TOKEN" --id gpu-2 --label linux --label model-forge \
  --remote --once --root /path/to/worker-root
resource-model-forge workers publish-tools --job job-1 --root /path/to/coordinator-root
# Cross-host runtime: publish a Python/engine archive by digest, then materialize it on the worker
# The archive must be relocatable (for example `python -m venv --copies`); absolute links are rejected.
resource-model-forge workers publish-runtime --python python3 --archive ./runtime.tar.gz \
  --package torch=2.4.1 --engine peft=0.12.0 --root /path/to/coordinator-root --out runtime-bundle.json
resource-model-forge workers runtimes --root /path/to/coordinator-root
resource-model-forge workers verify-runtime --bundle runtime-bundle.json \
  --coordinator http://127.0.0.1:18099 --token "$TOKEN" --root /path/to/worker-root
resource-model-forge workers join --coordinator http://127.0.0.1:18099 \
  --token "$TOKEN" --id gpu-2 --remote --runtime-bundle runtime-bundle.json \
  --root /path/to/worker-root
# A plan's "worker_runtime_sha256" makes workers schedule choose only compatible runtimes.
resource-model-forge workers result --job job-1 --coordinator http://127.0.0.1:18099 --token "$TOKEN"
resource-model-forge workers collect --job job-1 --coordinator http://127.0.0.1:18099 --token "$TOKEN" \
  --root /path/to/coordinator-root --out /path/to/coordinator-root/collected/job-1
# A worker result survives a coordinator outage; inspect and retry the outbox
resource-model-forge workers outbox --root /path/to/worker-root
resource-model-forge workers flush-outbox --coordinator http://127.0.0.1:18099 --token "$TOKEN" \
  --root /path/to/worker-root

# Two-root transport demo (fake copy engine, real HTTP/digest transfer)
bash docs/resources/model-forge/examples/remote-worker-demo.sh
# Cross-host runtime bundle demo (digest-pinned archive, extraction, probe, scheduling label)
bash docs/resources/model-forge/examples/remote-runtime-demo.sh
# Durable result outbox demo (fault-injected partition, retry, verified collection)
bash docs/resources/model-forge/examples/remote-outbox-demo.sh
# Image LoRA on a real GPU (concept dataset, diffusion training, CLIP eval, handoff)
bash docs/resources/model-forge/examples/image-lora.sh
# Commit-file-risk task on a 3B QLoRA base (governed acquisition, balanced suite)
bash docs/resources/model-forge/examples/commit-risk.sh

# Preflight a recipe's platform, GPU, and pinned toolchain
resource-model-forge engines qualify --recipe lora-sft
resource-model-forge engines qualify --recipe lora-sft --write-receipt toolchain.json --json
resource-model-forge engines qualify --recipe lora-sft --allow-unqualified --json

# Render a model card
resource-model-forge jobs report --id job-1
```

The complete fake-engine walkthrough is
[`walkthrough.sh`](../../docs/resources/model-forge/examples/walkthrough.sh). It exercises dataset
building, suite generation, planning, execution, evaluation, promotion, and the
model card without a GPU.

The first **measured** GPU qualification is in
[`docs/QUALIFICATION.md`](docs/QUALIFICATION.md) and is reproduced by
[`measured-lora.sh`](../../docs/resources/model-forge/examples/measured-lora.sh). It records a real
LoRA run (5.31 GiB peak VRAM, 206 s), a QLoRA run (4.46 GiB, rejected on
quality), an abliteration strength sweep (0.5 promoted, 1.0 rejected), the
rejected Q4/F16 GGUF exports, and a real image LoRA whose CLIP concept fidelity
rose from 0.498 to 0.763 on held-out references. A balanced commit-file-risk
specialist reached **0.8667** in 19.5 minutes and was promoted for
`review.local.commit-file-risk`; the optimized training shape is recorded in
[`docs/PERFORMANCE.md`](docs/PERFORMANCE.md). The image run is reproduced by
[`image-lora.sh`](../../docs/resources/model-forge/examples/image-lora.sh), and the commit-risk run by
[`commit-risk.sh`](../../docs/resources/model-forge/examples/commit-risk.sh). The host capacity policy
gap that blocked idle services from being reclaimed is documented there too.

Abliteration strength is a first-class recipe parameter:

```bash
resource-model-forge recipes show abliterate-noslop
# override it in a plan input:
# "overrides": {"strength": 0.5}
```

The local `tools/eval_chat_server.py` can serve a base model and an adapter for
held-out evaluation on a GPU without involving a production serving owner:

```bash
venv/bin/eval-chat --base "$MODEL" --adapter "$ADAPTER" --port 18082
```


## The full journey

```
raw data → ingest → dataset build → suite generation → plan → admitted job
        → engine run → exported artifact → held-out evaluation → gate
        → qualified → promotion → serving projection → serving plan/apply
        → rollback when needed
```

Each arrow is a durable artifact or receipt. The pieces:

| Stage | Command | Output |
|---|---|---|
| Data | `datasets ingest` → `datasets build` | canonical rows + split files + `dataset.json` + build report |
| Plan | `plans create` | immutable plan + digest |
| Execute | `jobs run [--admit \| --defer]` | logs + artifact + `run-receipt.json` (+ admission receipt) |
| Evaluate | `evaluation suite from-dataset` → `evaluation run` | suite + gate-ready evaluation result |
| Qualify | `jobs evaluate` | state transition + result |
| Compare | `experiments compare` | ranked eligible arms + comparison receipt |
| Promote | `variants promote` / `experiments promote` | catalog entry + serving projection |
| Serve | `adapters materialize` or `variants serve-plan` → `serve-apply` | adapter recipe, or model policy + apply/rollback receipts |
| Roll back | `variants rollback` / `serve-rollback` | restored variant and/or policy + receipt |
| Observe | `studio report` | text, JSON, or HTML operator dashboard |

The deeper references are [ACQUISITION.md](docs/ACQUISITION.md),
[DATASETS.md](docs/DATASETS.md), [EVALUATION.md](docs/EVALUATION.md),
[EXPERIMENTS.md](docs/EXPERIMENTS.md), [TASKS.md](docs/TASKS.md),
[PERFORMANCE.md](docs/PERFORMANCE.md), [VARIANTS.md](docs/VARIANTS.md), and
[ADAPTERS.md](docs/ADAPTERS.md).

## Recipes

| ID | Kind | Engine | Output | Use it for |
|---|---|---|---|---|
| `quantize-gguf` | quantize | `llama-quantize` | GGUF | Shrink a GGUF base; compare Q4/Q5 quality and footprint |
| `lora-sft` | lora_sft | `peft-sft` | adapter | Specialize a compact model on your own task traces |
| `qlora-sft` | qlora_sft | `peft-sft` | adapter | The same, with a smaller GPU envelope |
| `image-lora-sft` | image_lora_sft | `diffusers-lora` | adapter | Train a diffusion LoRA for image-tools to import and gate |
| `abliterate-default` | abliterate | `heretic` | full weights | Refusal suppression via training-free weight steering |
| `abliterate-noslop` | abliterate | `heretic` | full weights | Reduce filler, hedging, and sycophancy |
| `abliterate-terse` | abliterate | `heretic` | full weights | Shorten responses while guarding task accuracy |
| `merge-lora` | merge | `merge-export` | merged | Fold an adapter into a standalone base |
| `export-gguf` | export | `merge-export` | GGUF | Produce a servable single-file artifact |
| `distill-compact` | distill | `peft-sft` | adapter | Train a compact student from a pinned teacher |

Recipes are data (`cli/internal/catalog/recipes/*.json`) and are validated at
load. See [docs/RECIPES.md](docs/RECIPES.md) to add one.

## Engines

The CLI never guesses a capability from an OpenAI-compatible endpoint. Each
engine has an exact argv contract and a required executable:

| Engine | Env var | Default | Recipes |
|---|---|---|---|
| `llama-quantize` | `MODEL_FORGE_LLAMA_QUANTIZE` | `llama-quantize` | quantize |
| `peft-sft` | `MODEL_FORGE_PEFT_TRAINER` | none (must be set) | lora, qlora, distill |
| `audio-ctc-lora` | `MODEL_FORGE_AUDIO_CTC_TRAINER` | none (provisioned wrapper) | wav2vec2 CTC LoRA |
| `heretic` | `MODEL_FORGE_HERETIC` | `heretic` | abliterate |
| `merge-export` | `MODEL_FORGE_MERGE_TOOL` | none (must be set) | merge, export |

`plans explain` prints the exact command and reports missing tools; `--strict`
fails when a toolchain is unavailable. `engines doctor` probes all of them.
Reference Python adapters live in [`tools/`](tools/); they are unqualified
starting points, not bundled dependencies.

## The job lifecycle

```
planned -> admitted -> running -> exported -> evaluated -> qualified
             |            |                     |
             +-> interrupted (retry -> admitted)|
             +-> cancelled / failed             +-> rejected
```

Every transition is a compare-and-swap on the observed state and records the
reason plus an optional digest-pinned receipt. A stale writer gets a conflict,
not a silent overwrite. Plans, jobs, and evaluation results are content-digested.

`jobs admit-check` claims nothing. It says what the job would be admitted for
(RAM, VRAM, CPU, disk) and, given a run time, whether the host would start it
now or hold it, with the host's own reason. `jobs run --admit` takes those
claims and the disk reservation itself; `jobs run --defer` queues the job for
when the machine has room.

`jobs run` executes an admitted plan with the exact pinned argv, writes per-step
logs and a `run-receipt.json`, hashes the exported artifact, and transitions
`running -> exported`. With `--admit`, a planned job first acquires exact
VRAM/RAM/CPU claims and a disk reservation through the capacity owner, records
the lease receipt, heartbeats it for the job's lifetime, and settles it on every
exit. Without `--admit`, the job must already be admitted. `--dry-run` prints the
commands without executing anything.

## What it does not do

- It does not run inference, choose a serving provider, or register a role.
- It does not download weights. Base, dataset, adapter, and teacher artifacts
  must already be pinned and admitted by their owners.
- It does not own an inference runtime. `wav2vec2-ctc-lora` is a pinned,
  audio-specific reference training route; its output has no current Audio
  Tools serving integration. Other external trainers and serving tools remain
  owner-pinned.
- It does not host a judge model or a remote eval fleet. It runs deterministic
  local graders over an OpenAI-compatible endpoint or a pinned command; a rubric
  or judge is a `command` grader the operator supplies.
- It does not edit serving policy automatically or route traffic. Promotion
  writes a catalog entry and a serving projection. `serve-plan`/`serve-apply` are
  explicit opt-in adapters for llama.cpp policy, Ollama policy, or an AI Gateway
  candidate list; they change only the file the operator supplies and never
  remove an existing entry. The serving owner still restarts, verifies, and
  activates it.
- It does not claim that a successful gate grants monetized, hosted, or
  redistribution rights. Rights stay with `ai-provider-go/policy` and the
  operator's business context.

## Portability

The control plane is Go and portable. The engines are not: PyTorch/PEFT is
qualified on Linux + NVIDIA first, CPU is a slow path, macOS Metal is
experimental, and Windows should use WSL2 until a native adapter is proven.
`doctor` reports what the host actually has; the resource fails closed rather
than substituting an engine.

## Development

```bash
make test
make demo
vrooli resource validate model-forge
```
