# Text adapters

A text adapter is not a small model. It is a delta that only means something
next to one exact base artifact. Model Forge now indexes promoted adapters
separately from models and records what each serving target can actually do with
them.

For the complete OpenCode tool-use path — dataset, tool-schema-aware trainer,
GGUF LoRA conversion, Ollama derived model, policy/evidence, and a verified
multi-turn image-tools run — see
[OPENCODE-TOOL-ADAPTER.md](OPENCODE-TOOL-ADAPTER.md).

Without this layer, `variants serve-plan` could project a LoRA into a policy that
points at weights the runtime cannot load. The adapter catalog makes that
failure explicit before a server is restarted.

## Record

`packages/modelvariant/adaptercatalog` stores one immutable record per adapter:

| Field | Meaning |
|---|---|
| `kind` | `lora`, `loha`, `dora`, or `ia3` |
| `base_model_id`, `base_digest` | The exact base **weights** the adapter was trained against (`model.safetensors` or the source GGUF, not a config or tokenizer file) |
| `target_modules`, `rank`, `alpha` | The PEFT binding |
| `format` | `safetensors` or `gguf` |
| `artifact` | Files, digests, and the adapter rights record |
| `serving` | Per-target mode, evidence, command template, and notes |
| `ready`, `pending` | Structural admissibility and what remains unproven |

`ready` means the record is complete enough to offer to a compatible target. It
does not mean a live run produced good output; the held-out gate is still the
quality decision.

## Compatibility matrix

| Target | GGUF adapter | safetensors adapter | Meaning |
|---|---|---|---|
| `llama-cpp` | `hot_load` | `merge_required` | llama.cpp loads GGUF LoRA with `--lora`; a safetensors adapter must be converted or merged |
| `ollama` | `derived_model` | `derived_model` | A Modelfile `ADAPTER` line plus `ollama create` makes a new tag; Ollama does not hot-load into an existing tag |
| `vllm` | `unsupported` | `hot_load` | vLLM expects its own safetensors LoRA and `--enable-lora` |
| `ai-gateway` | `via_provider` | `via_provider` | The gateway routes to a provider role; it never loads weights |
| `image-tools` | `unsupported` | `unsupported` | Image adapters use `variants adapter-manifest`, not this catalog |

Every row carries an evidence sentence and, where applicable, a command
template. The matrix is a closed vocabulary, not a guess about a backend.

## Lifecycle

Promotion registers an adapter automatically when the job's output kind is
`adapter` and the recipe serves a text runtime. An `image-lora-sft` job
(`image_lora_sft` kind, `diffusers-lora` engine) is not registered here. It is
trained by the reference diffusion trainer, evaluated by the CLIP concept
fidelity grader, and handed to image-tools with `variants adapter-manifest`.
image-tools owns the architecture/readiness gate.

```bash
resource-model-forge variants promote --job job-lora
```

Registration verifies the artifact bytes, copies the base weight digest, rights,
rank, target modules, and the serving matrix, and writes:

```
<data-root>/adapters/<adapter-id>.json
```

A changed adapter must use a new id. Re-registering identical content is
idempotent; reusing an id with different bytes or metadata is refused.

Inspect and check it:

```bash
resource-model-forge adapters list
resource-model-forge adapters show --id job-lora
resource-model-forge adapters check --id job-lora --target ollama
resource-model-forge adapters check --id job-lora --target llama-cpp
```

`adapters check` exits non-zero for `merge_required`, `unsupported`, or
`via_provider`, so a script cannot mistake a compatibility note for a green
light.

## Materializing a serving recipe

Model Forge writes the exact base-plus-adapter recipe; the serving owner runs it.

```bash
# Ollama: write a Modelfile and the `ollama create` command
resource-model-forge adapters materialize \
  --id job-lora \
  --target ollama \
  --base-model qwen3:1.7b \
  --model-id model-forge/code-local:lora-1 \
  --out /path/to/adapter-recipe

# llama.cpp: write the --lora launch command
resource-model-forge adapters materialize \
  --id job-lora \
  --target llama-cpp \
  --base-model /abs/path/base.gguf \
  --out /path/to/adapter-recipe

# vLLM: write the --enable-lora launch command
resource-model-forge adapters materialize \
  --id job-lora \
  --target vllm \
  --base-model Qwen/Qwen3-1.7B \
  --out /path/to/adapter-recipe
```

Ollama materialization writes a `Modelfile`:

```text
FROM qwen3:1.7b
ADAPTER /abs/path/adapters/job-lora.safetensors
```

and records:

```text
ollama create model-forge/code-local:lora-1 -f /abs/path/Modelfile
```

The recipe is written to `adapter-recipe.json` with the generated-file digests.
Model Forge never runs the command, restarts the runtime, or marks the derived
model ready.

## Refusal at the model-serving boundary

`variants serve-plan` now refuses an adapter projection:

```text
variant job-lora is an adapter, not a servable model; on ollama: an Ollama
Modelfile ADAPTER line creates a derived model through `ollama create` ...
Use `resource-model-forge adapters materialize ...`
```

This is deliberate. A serving policy points one role at one model entry; an
adapter needs either a derived model, a launch flag, or a merge. Silently
projecting it as a model would create a route the backend cannot serve.

## Boundaries

- The catalog does not train, convert, merge, quantize, or serve.
- It does not prove output quality; the held-out evaluation does.
- It does not choose a base or a rank; the plan and recipe own those.
- It does not edit a serving policy; `variants serve-plan` and the serving owner
  do that after the adapter is materialized as a model.
- Image adapters remain image-tools' domain and use `variants adapter-manifest`;
  image-tools imports that bundle with `adapters import-bundle` and writes its own receipt.

## Image adapters you trained

The image path is the same lifecycle with a different engine and grader:

```bash
# train and evaluate through the normal plan/job surface
bash docs/resources/model-forge/examples/image-lora.sh

# promote and produce the image-tools handoff
resource-model-forge variants adapter-manifest \
  --role image.local.character --architecture sd15
image-tools adapters import-bundle \
  "$RESOURCE_DATA_ROOT/catalog/serving/image.local.character-image-tools/image-adapter-handoff.json" --wait
```

The handoff names exactly one diffusers weight file
(`pytorch_lora_weights.safetensors`). A training job keeps the PEFT copy,
checkpoints, and receipt, so `PlanImageAdapter` selects the diffusers weight by
its canonical name rather than by directory order.

Import is not readiness. The imported adapter is registered with
`ready:false` and `enabled:false`. An attended GPU run must produce an
`image-tools.adapter-execution-proof/v1` record; only an operator may then
create the readiness attestation and flip `ready`. Model-forge produces the
training and evaluation evidence, never the operator decision.
