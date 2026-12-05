# Reference tools

These scripts are **reference adapters**, not bundled dependencies. The control
plane invokes an engine only when the corresponding `MODEL_FORGE_*` environment
variable points at an executable.

| Script | Engine | Env var | Status |
|---|---|---|---|
| `peft_train.py` | `peft-sft` | `MODEL_FORGE_PEFT_TRAINER` | Reference, unqualified |
| `abliterate.py` | `heretic` | `MODEL_FORGE_HERETIC` | Reference, CPU self-test passes |
| `merge_adapter.py` | `merge-export` | `MODEL_FORGE_MERGE_TOOL` | Reference, unqualified |

`abliterate.py` is Vrooli's owned directional-ablation core, not a copy of the
archived heretic CLI. It turns contrast prompts into per-layer difference
directions, orthogonalizes `o_proj`/`down_proj` weights, and writes an
`abliteration_receipt.json` with the prompt digest, direction norms, module
list, and environment. Run `python3 abliterate.py --self-test` to prove the
projection math without torch; real execution requires torch and transformers
and the weights must already be local.

## Why they are not installed automatically

- They require PyTorch/Transformers/PEFT (and optionally bitsandbytes), which are
  large, GPU-sensitive dependencies.
- The repository's model governance expects a pinned, reviewed toolchain with a
  build/receipt story, not an unpinned `pip install` at job time.
- A production owner may prefer a container, a signed binary, or a different
  trainer. The argv contract is the stable seam.

## Using them

```bash
python3 -m venv .venv
. .venv/bin/activate
pip install torch transformers peft bitsandbytes

export MODEL_FORGE_PEFT_TRAINER="$PWD/resources/model-forge/tools/peft_train.py"
export MODEL_FORGE_HERETIC="$PWD/resources/model-forge/tools/abliterate.py"
export MODEL_FORGE_MERGE_TOOL="$PWD/resources/model-forge/tools/merge_adapter.py"

resource-model-forge plans explain --file plan.json --strict
```

The scripts set `HF_HUB_OFFLINE=1` and `TRANSFORMERS_OFFLINE=1`. The base model,
dataset, adapter, and any GGUF converter must already be locally present and
pinned. Acquisition belongs to the owning resource or storage policy.

## What the scripts record

- `peft_train.py` writes `<output>/training_receipt.json` with the recipe,
  base/dataset identity, parameters, row/token counts, and package versions.
- `abliterate.py` writes `<output>/abliteration_receipt.json` with the config,
  contrast-prompt digest, direction norms per layer, modified/skipped module
  counts, strength, seed, and package versions.
- `merge_adapter.py` writes `<output>.receipt.json` with the base/adapter
  identity, format, quantization, converter argv, and package versions.

Keep those receipts with the plan and job. They are the bridge between the
control plane's lineage and the engine's actual execution.
