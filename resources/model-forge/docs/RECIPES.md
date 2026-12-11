# Recipe catalog

Recipes are reviewed data in
[`../cli/internal/catalog/recipes/`](../cli/internal/catalog/recipes). The
catalog is embedded in the CLI and validated at load. An operator may replace it
with `--catalog PATH`, but the replacement must pass the same validation; there
is no silent merge.

## Shape

```json
{
  "id": "lora-sft",
  "display_name": "LoRA supervised fine-tune",
  "kind": "lora_sft",
  "engine": "peft-sft",
  "description": "...",
  "when_to_use": ["..."],
  "not_for": ["..."],
  "inputs": {
    "base_formats": ["safetensors"],
    "requires_dataset": true,
    "requires_adapter": false,
    "requires_teacher": false,
    "requires_gpu": true
  },
  "parameters": {
    "rank": 16,
    "alpha": 32,
    "dropout": 0.05,
    "epochs": 2,
    "learning_rate": 0.0002,
    "batch_size": 4,
    "gradient_accumulation": 4,
    "max_seq_len": 2048,
    "target_modules": ["q_proj", "v_proj"],
    "seed": 42
  },
  "outputs": {
    "kind": "adapter",
    "format": "safetensors",
    "serving": ["ollama", "llama-cpp-server"]
  },
  "requirements": {
    "tools": ["peft-trainer"],
    "min_vram_gb": 12,
    "min_ram_gb": 16,
    "min_disk_gb": 8,
    "platforms": ["linux/amd64"],
    "notes": ["..."]
  },
  "evaluation": {
    "required": true,
    "primary_metric": "pass_rate",
    "min_delta": 0.02,
    "guardrails": {"refusal_rate": 0.01}
  },
  "rights": {
    "redistribution": "allowed-with-obligations",
    "obligations": ["..."]
  },
  "provenance": {
    "source_kind": "operator",
    "source": "model-forge initial catalog",
    "confidence": "high",
    "observed_at": "2026-12-04"
  }
}
```

## Catalog

| Recipe | Kind | Output | Use |
|---|---|---|---|
| `quantize-gguf` | `quantize` | GGUF | reduce serving cost |
| `lora-sft` | `lora_sft` | adapter | specialize a text model on task traces |
| `qlora-sft` | `qlora_sft` | adapter | adapter training under a tighter memory budget |
| `image-lora-sft` | `image_lora_sft` | adapter | train a diffusion LoRA for image-tools to import and gate |
| `abliterate-default` | `abliterate` | full model | remove refusals with ARA/directional ablation |
| `abliterate-noslop` | `abliterate` | full model | reduce filler, hedging, and sycophancy |
| `abliterate-terse` | `abliterate` | full model | shorten and tighten output |
| `merge-lora` | `merge` | full model | fold an adapter into its base |
| `export-gguf` | `export` | GGUF | export a servable runtime artifact |
| `distill-compact` | `distill` | adapter | transfer a teacher into a smaller base |

`abliterate-*` recipes use the `heretic` engine. The repository ships a
reference adapter at `tools/abliterate.py`; it is a directional-ablation core
with a CPU `--self-test`, not a vendored copy of the archived upstream CLI.
Set `MODEL_FORGE_HERETIC` to the reviewed adapter before running one.

`abliterate` also exposes `strength` (0–2, default 1.0) as a first-class
parameter. It is the projection scale applied to each selected output
projection. The measured sweep in [`QUALIFICATION.md`](QUALIFICATION.md) found
that 0.5 reduced the style slop rate without increasing refusals, while 1.0 did
not meet the slop gate and increased refusals. Tune it explicitly; do not assume
stronger is better.

`image-lora-sft` uses the dedicated `image_lora_sft` kind and `diffusers-lora`
engine. The modality is explicit rather than inferred from a text recipe: the
trainer reads images plus captions, targets UNet attention projections, and
writes both PEFT and diffusers-format LoRA weights. The diffusers weight
(`pytorch_lora_weights.safetensors`) is the import candidate for image-tools.

The recipe adds two parameters: `resolution` (a multiple of 64 in 256..1024)
and `architecture` (for example `sd15`, `sdxl`, or `flux`). The base must be a
pinned diffusers snapshot or a single-file checkpoint. `image-tools` still owns
import, architecture compatibility, readiness, and composition; model-forge
never marks an image adapter ready.

## Rules

- `id` is a lowercase identifier and must equal its catalog key.
- `kind` is one of `quantize`, `lora_sft`, `qlora_sft`, `image_lora_sft`,
  `abliterate`, `merge`, `export`, `distill`.
- `engine` is one of the registered engines.
- `inputs.base_formats` is non-empty; `*` means any.
- `outputs.kind` and `outputs.format` must be explicit.
- `requirements.tools` must be non-empty.
- If `evaluation.required` is true, `primary_metric` must be named.
  `min_delta` (required improvement) and `tolerance` (allowed non-inferiority
  regression) must be between 0 and 1; when `tolerance` is greater than zero it
  replaces `min_delta` with a non-inferiority check.
- `evaluation.min_primary` is an optional absolute floor on the primary metric.
  Use it for a role contract that requires a minimum usable quality, not merely
  an improvement over the base.
- Preservation recipes (`export-gguf`, `quantize-gguf`, `merge-lora`) use
  `tolerance: 0.05`, `guardrail_cases: {pass_rate: 3, refusal_rate: 1}`, and
  `require_fidelity: true`. A faithful export must not be rejected merely
  because a finite style suite moved by one case, but it must also present an
  artifact parity receipt. `evaluation gate --fidelity` and
  `jobs evaluate --fidelity` attach that receipt; the gate refuses the
  candidate when the receipt is absent, the candidate digest does not match,
  the chat template changed, or the fidelity source is not a planned base file.
- `guardrail_cases` is an absolute budget for a finite suite. A rate guardrail
  below `1/case_count` cannot be observed: a 2% refusal threshold on a 24-case
  suite is stricter than one case. The gate counts the cases where the
  candidate crossed a binary guardrail that the base did not and compares that
  count to the budget. When a metric appears in both `guardrails` and
  `guardrail_cases`, the case budget wins.
- `verify-gguf --allow-quantized` dequantizes quantized tensors and compares
  them to the source with a family-specific relative-L2 budget (Q4_K 0.12,
  Q6_K 0.04, Q8 0.015) plus a cosine floor. It accepts either a safetensors
  directory or a GGUF file as `--source`, so a quantize step can be checked
  against its immediate F16 source rather than a re-derived safetensors tree.
- `rights.redistribution` must be explicit.
- Provenance must be complete.

## Parameter bounds

`image_lora_sft` requires a positive `rank` (1..256), a positive `alpha`, a
`dropout` in 0..0.5, a learning rate in (0,1], at least one target module, a
`resolution` that is a multiple of 64 in 256..1024, and a non-empty
`architecture`.

| Kind | Required | Bounds |
|---|---|---|
| `quantize` | `quantization` | `Q4_0`, `Q5_0`, `Q4_K_M`, `Q5_K_M`, `Q6_K`, `Q8_0`, `F16` |
| `lora_sft`, `distill` | `rank`, `alpha`, `learning_rate`, `target_modules` | rank 1–256; dropout 0–0.5; epochs 0–100 |
| `qlora_sft` | the above plus `quantization_bits` | bits 4 or 8 |
| `abliterate` | `recipe_config`, `score_targets` | KL weight 0–10; strength 0–2 |
| `merge`, `export` | output format | optional quantization label |

Overrides in a plan input are merged onto the recipe defaults and revalidated.
A bad override is rejected before a plan exists.

## Adding a recipe

1. Add the JSON file to `cli/internal/catalog/recipes/`.
2. Run `resource-model-forge recipes validate`.
3. Add a plan test or extend `../../../docs/resources/model-forge/examples/walkthrough.sh`.
4. If the recipe needs a new engine, follow
   [ENGINE-CONTRACT.md](ENGINE-CONTRACT.md).
5. Record the provenance source and observation date. A recipe is a policy
   claim, not just configuration.

## What does *not* belong in a recipe

- Prompts or dataset bodies.
- Credentials or endpoints.
- A concrete model ID. The base and dataset are plan inputs, not recipe data.
- A serving route. That belongs to AI Gateway and the serving resource.
