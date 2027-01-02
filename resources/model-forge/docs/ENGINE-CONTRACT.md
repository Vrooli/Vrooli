# Engine contract

An engine is a pinned executable plus an argv builder. The CLI never executes a
shell; it resolves the exact executable and passes an argument vector.

The engine registry is closed in `packages/modelvariant/engines.go`. A plan may
only name an engine in that registry. If the tool is missing, the plan is
**not executable**; there is no fallback to a different engine.

## Resolution

| Engine | Env var | Default | Missing behavior |
|---|---|---|---|
| `llama-quantize` | `MODEL_FORGE_LLAMA_QUANTIZE` | `llama-quantize` | refuses |
| `peft-sft` | `MODEL_FORGE_PEFT_TRAINER` | none | refuses |
| `audio-ctc-lora` | `MODEL_FORGE_AUDIO_CTC_TRAINER` | none | refuses |
| `diffusers-lora` | `MODEL_FORGE_IMAGE_LORA_TRAINER` | none | refuses |
| `heretic` | `MODEL_FORGE_HERETIC` | `heretic` | refuses |
| `merge-export` | `MODEL_FORGE_MERGE_TOOL` | none | refuses |

`plans explain` shows the exact executable and argv. `engines doctor` reports
the probe result for every engine. `--strict` makes an unavailable toolchain a
non-zero exit.

## Qualification

`engines qualify --recipe ID` is the recipe-level preflight. It checks:

- the recipe engine is in the closed registry and supports the recipe kind;
- the host platform is in the recipe's declared `platforms` (an empty list
  accepts every host; an OS-only value such as `linux` accepts every arch);
- a GPU is present when `requires_gpu` is true;
- the engine's pinned tool resolves.

It returns typed issue codes — `engine_unknown`, `engine_kind_mismatch`,
`unsupported_platform`, `gpu_unavailable`, `missing_tool`,
`toolchain_unavailable` — each with a remediation, and exits non-zero unless
`--allow-unqualified` is set. `--gpu` / `--no-gpu` override detection;
`MODEL_FORGE_GPU_AVAILABLE=true|false` also overrides it.

Qualification is not a run. A ready result still needs capacity admission, a
measured execution, and a held-out evaluation.

## `llama-quantize`

```
llama-quantize <input.gguf> <output.gguf> <quantization>
```

The input is the plan's base GGUF file. The output path is the plan output.
The quantization label is one of the recipe-supported values.

The managed path is `resources/llama-cpp-server`, which already owns the pinned
build receipt and `llama-quantize` tool identity. Point
`MODEL_FORGE_LLAMA_QUANTIZE` at that exact binary, not a host PATH substitute.

## `peft-sft`

```
<trainer> \
  --base <model directory or comma-separated base files> \
  --dataset <comma-separated dataset files> \
  --dataset-id <id> --dataset-revision <revision> --dataset-split <split> \
  --output <adapter directory> \
  --recipe <lora_sft|qlora_sft|distill> \
  --rank <n> --alpha <n> --dropout <f> --epochs <f> \
  --learning-rate <f> --batch-size <n> --gradient-accumulation <n> \
  --max-seq-len <n> --target-modules <comma-separated> --seed <n> \
  [--quantization-bits <4|8>] [--teacher <comma-separated teacher files>]
```

When every pinned base file shares one directory, the engine passes that
directory as `--base` so the trainer can resolve `config.json`, tokenizer files,
and weights normally. The plan still re-verifies every pinned file digest before
execution; the directory is a loading convenience, not a relaxed pin. A single
GGUF file is passed as the file path.

The trainer must:

- read only the supplied base and dataset files;
- write only the adapter to `--output` and its own checkpoints under the job
  work directory;
- record the dataset identity it was given in a receipt;
- never download weights or data;
- fail closed on a missing dependency.

[`../tools/peft_train.py`](../tools/peft_train.py) is a reference adapter. It is
not bundled or automatically installed.

## `audio-ctc-lora`

```
<trainer> \
  --base <local Wav2Vec2 model directory> \
  --base-model-id <model id> --base-revision <immutable revision> \
  --dataset <single pinned JSONL/NDJSON manifest> \
  --file-pins <job runtime dataset-file-pins.json> --plan-sha256 <plan digest> \
  --dataset-id <id> --dataset-revision <revision> --dataset-split <split> \
  --output <adapter directory> --work-dir <job work directory> \
  --rank <n> --alpha <n> --dropout <f> --epochs <f> \
  --learning-rate <f> --batch-size <n> --gradient-accumulation <n> \
  --max-audio-seconds <1..60> --target-modules <comma-separated> --seed <n> \
  [--max-steps <n>] [--resume-from <checkpoint-or-latest-pointer>]
```

The recipe is specific to `Wav2Vec2ForCTC`: it loads a local processor and
checkpoint, validates every waveform against the exact file pins projected
from `Plan.Dataset`, uses speaker-and-
environment connected components for its internal train/dev split, and
optimizes the CTC objective through PEFT LoRA. Audio is restricted to
uncompressed PCM WAV at the processor's sample rate; conversion and resampling
must be a separately versioned preprocessing step. No model or dataset is
downloaded. Checkpoints bind the model/dataset digests and effective recipe
parameters; at most two checkpoints are retained.

The runtime file-pins sidecar is bound by path, digest and byte length in the
job receipt. This keeps argv bounded for datasets containing thousands of
waveforms while the immutable plan and pre-run verifier still bind every file.

The output is a Hugging Face PEFT adapter with processor assets and a
transcript-free training receipt. It has **no declared serving runtime** today:
the current Audio Tools Whisper and Sherpa runtimes cannot consume this output.
This recipe establishes the shared training seam, not end-to-end Audio Tools
qualification or model promotion. Any candidate still needs a separately owned
inference/export path and a sealed, owner-reviewed acoustic holdout.

## `diffusers-lora`

```
<trainer>   --base <diffusers directory or single-file checkpoint>   --dataset <comma-separated dataset files>   --dataset-id <id> --dataset-revision <revision> --dataset-split <split>   --output <adapter directory>   --recipe image_lora_sft   --rank <n> --alpha <n> --dropout <f> --epochs <f>   --learning-rate <f> --batch-size <n> --gradient-accumulation <n>   --max-seq-len <n> --target-modules <comma-separated>   --resolution <n> --architecture <sd15|sdxl|flux|...> --seed <n>   [--max-steps <n>] [--resume-from <checkpoint>]
```

The engine passes the diffusers snapshot root when the plan pins
`model_index.json`; the individual component files remain digest-pinned and are
re-verified before execution. The trainer must:

- read only the supplied base and image dataset;
- write the PEFT adapter, a diffusers-format `pytorch_lora_weights.safetensors`,
  a training receipt, and bounded checkpoints;
- never download weights or data;
- never import into image-tools or mark an adapter ready.

`image-lora-sft` is a separate kind (`image_lora_sft`), not text `lora_sft` with
different data. Its evaluation is a visual grader: base and adapter generate the
same seeded images and a CLIP-based grader compares concept fidelity on
held-out references. `image-tools` still owns architecture compatibility,
import, readiness, and composition.

[`../tools/image_lora_train.py`](../tools/image_lora_train.py) is the reference
adapter; [`../tools/build_image_dataset.py`](../tools/build_image_dataset.py)
builds an owned concept dataset, and
[`../tools/image_lora_eval.py`](../tools/image_lora_eval.py) is the reference
visual grader.

## `heretic`

```
<heretic> <base model> \
  --config <recipe config> \
  --output <full model directory> \
  --score-targets <comma-separated> \
  --kl-weight <f> --seed <n> [--max-steps <n>] [--strength <0..2>]
```

The process also receives `HERETIC_CONFIG_FILE=<recipe config>`.

Heretic is training-free behavior modification, not SFT. The reference is
`p-e-w/heretic` (AGPL-3.0, archived 2026-11-28). A production owner should pin
or own the modifier/scorer implementation rather than depend on the archived
interactive CLI.

## `merge-export`

```
<merge-tool> \
  --base <comma-separated base files> \
  --output <artifact> \
  --format <safetensors|gguf> \
  --kind <merged|gguf|full> \
  [--adapter <comma-separated adapter files>] \
  [--quantization <Q4_K_M|...>]
```

[`../tools/merge_adapter.py`](../tools/merge_adapter.py) is a reference adapter.
For GGUF it requires `MODEL_FORGE_GGUF_CONVERTER` (the pinned llama.cpp
converter) and, when quantizing, `MODEL_FORGE_LLAMA_QUANTIZE`.

## Adding an engine

1. Implement `modelvariant.Engine`: `Name`, `Supports`, `Build`, `Probe`.
2. Register it in `NewRegistry`.
3. Add an argv test and a missing-tool test in
   `packages/modelvariant/modelvariant_test.go`.
4. Add its tool name to the relevant recipe `requirements.tools`.
5. Document the env var and exact argv here.

An engine does not get its own ledger, plan format, or gate. Those are shared.
