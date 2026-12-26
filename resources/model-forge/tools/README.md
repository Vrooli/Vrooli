# Reference tools

These scripts are **reference adapters**, not bundled dependencies. The control
plane invokes an engine only when the corresponding `MODEL_FORGE_*` environment
variable points at an executable.

| Script | Engine | Env var | Status |
|---|---|---|---|
| `peft_train.py` | `peft-sft` | `MODEL_FORGE_PEFT_TRAINER` | Reference, tool-schema-aware |
| `audio_ctc_lora_train.py` | `audio-ctc-lora` | `MODEL_FORGE_AUDIO_CTC_TRAINER` | Pinned PCM-WAV Wav2Vec2 CTC route; no product serving integration |
| `build_opencode_tool_dataset.py` | dataset builder | — | Reference, OpenCode tool surface |
| `build_agent_manager_dataset.py` | dataset builder | — | Reference, Agent Manager event log |
| `eval_agent_tools.py` | behavior eval | — | Reference, held-out tool-use gate |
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
export MODEL_FORGE_AUDIO_CTC_TRAINER="$PWD/resources/model-forge/tools/audio_ctc_lora_train.py"
export MODEL_FORGE_HERETIC="$PWD/resources/model-forge/tools/abliterate.py"
export MODEL_FORGE_MERGE_TOOL="$PWD/resources/model-forge/tools/merge_adapter.py"

resource-model-forge plans explain --file plan.json --strict
```

The scripts set `HF_HUB_OFFLINE=1` and `TRANSFORMERS_OFFLINE=1`. The base model,
dataset, adapter, and any GGUF converter must already be locally present and
pinned. Acquisition belongs to the owning resource or storage policy.

`tools/provision_toolchain.py` also writes
`<data-root>/toolchain/toolchain.env`. `resource-model-forge` reads that file
when a `MODEL_FORGE_*` variable is not already in the process environment, so
`doctor` and plan qualification are ready immediately after provisioning
without a manual shell export. A process value still wins, which allows one
engine to be overridden for a single run.

## What the scripts record

- `peft_train.py` writes `<output>/training_receipt.json` with the recipe,
  base/dataset identity, parameters, row/token counts, tool rows, and package
  versions. It passes each row's `tools` into the chat template and masks every
  assistant span (including tool-call XML) for Granite, ChatML, and Llama 3
  templates.
- `audio_ctc_lora_train.py` accepts only local pinned PCM-WAV and JSONL files,
  validates exact audio FilePins, creates speaker/environment-disjoint train
  and dev groups, and writes a transcript-free CTC loss and lineage receipt.
  Provisioning creates a digest-checking wrapper in Model Forge's isolated
  environment. The resulting HF adapter is not served by Audio Tools today.
- `build_opencode_tool_dataset.py` writes JSONL rows with the exact OpenCode
  `shell`/`read`/`write`/`edit`/`glob`/`grep` schemas, multi-turn tool calls,
  tool results, image-tools commands, and contrast rows for empty results,
  unknown tools, wrong CLI shapes, command-not-found, timeouts, and false
  background claims. It normalizes the legacy `bash` alias to `shell`, skips
  unknown tools without poisoning a whole session, trims long sessions at a
  user boundary, and can append bounded successful trajectories from a
  read-only OpenCode session store.
- `build_agent_manager_dataset.py` reads the Agent Manager `run_events` SQLite
  log read-only, pairs `tool_call`/`tool_result` events, normalizes Codex `exec`
  scripts and `/bin/bash -lc` wrappers to the `shell` tool, and emits real
  project-CLI trajectories. The durable `runs/*/transcript.ndjson` files are
  empty on this host; the event table is the authoritative corpus.
- `abliterate.py` writes `<output>/abliteration_receipt.json` with the config,
  contrast-prompt digest, direction norms per layer, modified/skipped module
  counts, strength, seed, and package versions.
- `merge_adapter.py` writes `<output>.receipt.json` with the base/adapter
  identity, format, quantization, converter argv, and package versions.

Keep those receipts with the plan and job. They are the bridge between the
control plane's lineage and the engine's actual execution.

## Tests

```bash
cd resources/model-forge/tools
python3 -m unittest test_peft_train test_build_opencode_tool_dataset test_build_agent_manager_dataset test_eval_agent_tools -v
```
