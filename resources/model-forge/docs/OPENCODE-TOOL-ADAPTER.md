# Training a local model to work with OpenCode

This is the end-to-end recipe for turning a chat-capable local model into a
measured OpenCode agent. It is the path that produced
`model-forge/granite-opencode:lora-v2`: an abliterated Granite 4.1 8B adapter
trained on the real OpenCode tool surface, served by Ollama, admitted by the
v2 tool suite, and driven by OpenCode through a multi-turn image-tools session.

The pieces are deliberately separate:

1. the **dataset builder** owns the OpenCode tool schemas and trajectories;
2. the **trainer** owns chat-template rendering, tool-schema injection, and
   assistant-only loss masking;
3. the **adapter** is a delta on the exact base, never a second model;
4. the **probe suite** is the admission gate over the real tool surface;
5. the **projection** exposes only probe-admitted models to OpenCode.

## 1. Build the tool-use dataset

```bash
python3 resources/model-forge/tools/build_opencode_tool_dataset.py \
  --out /tmp/opencode-tool-train.jsonl \
  --heldout-out /tmp/opencode-tool-heldout.jsonl \
  --heldout-every 12 \
  --opencode-db "$HOME/.local/share/opencode/opencode.db" \
  --max-real 600
```

Each row carries:

- the exact `shell`, `read`, `write`, `edit`, `glob`, and `grep` schemas;
- a system prompt that names the image-tools command shape and forbids false
  background or success claims;
- one or more assistant turns with `tool_calls`, followed by tool results;
- canonical multi-turn, image, file, shell, and error trajectories;
- contrast rows for empty results, unknown tools, wrong CLI shapes,
  command-not-found, timeouts, and unavailable image tools;
- optional real successful trajectories from the read-only OpenCode store.

The builder normalizes the legacy `bash` alias to `shell`, filters to completed
known calls, skips unknown tools without dropping the whole conversation, trims
long sessions at a user boundary, and deduplicates. It never writes to the
store. The current local store yields 125 real rows (305 total) rather than the
40 rows used for v2. See
[OPENCODE-TRAINING-MATURITY.md](OPENCODE-TRAINING-MATURITY.md) for the
evaluation-first next step.

For project-specific CLI behavior, add the Agent Manager event-log corpus:

```bash
python3 resources/model-forge/tools/build_agent_manager_dataset.py \
  --db scenarios/agent-manager/data/agent-manager.db \
  --out /tmp/agent-manager-train.jsonl \
  --heldout-out /tmp/agent-manager-heldout.jsonl \
  --max-runs 500 --max-rows 300
```

It reads the 2.68M-event `run_events` table, pairs 404k calls with 727k
results, and extracts real `search-hub`, `git-control-tower`, `prompt-manager`,
`jq`, scenario, and test commands. A 500-run sample yields a small but genuine
project-CLI set; increase the scan to grow it.

## 2. Train the adapter

Use the pinned model-forge toolchain. The trainer now passes each row's `tools`
into the tokenizer's chat template and masks every assistant span, including
tool-call XML, for Granite, ChatML, and Llama 3 templates.

```bash
export PATH="$HOME/.local/share/vrooli/resources/model-forge/toolchain/venv/bin:$PATH"

peft-trainer \
  --base ~/.local/share/vrooli/resources/model-forge/artifacts/bases/granite-4.1-8b-abliterated \
  --dataset /tmp/opencode-tool-train.jsonl \
  --dataset-id opencode-tool-use --dataset-revision local-v2 \
  --output ~/.local/share/vrooli/resources/model-forge/artifacts/adapters/granite-opencode-lora-v2 \
  --recipe qlora_sft --rank 16 --alpha 32 --dropout 0.05 \
  --epochs 6 --learning-rate 2e-4 \
  --batch-size 1 --gradient-accumulation 8 --max-seq-len 2048 \
  --target-modules q_proj,k_proj,v_proj,o_proj \
  --quantization-bits 4 --completion-only \
  --optim paged_adamw_8bit --warmup-ratio 0.03 \
  --attn-implementation sdpa --seed 43 --overwrite
```

The receipt records the base, dataset identity, tool-row count, trainable
parameters, peak VRAM, loss, and throughput. The reference run trained 196
rows for 6 epochs in about 20 minutes on a 16 GiB RTX 4070 Ti SUPER at 10.6 GiB
peak VRAM and 0.10 train loss.

## 3. Serve the adapter from the exact Ollama base

Convert the PEFT adapter to GGUF and create a derived Ollama model. This keeps
the original base weights and its chat template, so the tool-call format is
unchanged.

```bash
CONVERT="$HOME/.local/share/vrooli/resources/model-forge/toolchain/llama.cpp-b12224/convert_lora_to_gguf.py"
ADAPTER_DIR="$HOME/.local/share/vrooli/resources/model-forge/artifacts/adapters/granite-opencode-lora-v2"
python3 "$CONVERT" \
  --base "$HOME/.local/share/vrooli/resources/model-forge/artifacts/bases/granite-4.1-8b-abliterated" \
  --outfile "$ADAPTER_DIR/adapter_model.gguf" --outtype f16 "$ADAPTER_DIR"

cat > "$ADAPTER_DIR/Modelfile.gguf" <<EOF
FROM huihui_ai/granite4.1-abliterated:8b
ADAPTER $ADAPTER_DIR/adapter_model.gguf
PARAMETER num_ctx 16384
PARAMETER temperature 0.1
PARAMETER top_p 0.9
PARAMETER num_predict 4096
EOF

OLLAMA_HOST=http://127.0.0.1:11434 \
  "$HOME/.vrooli/artifacts/ollama/0.30.10/ollama_linux_amd64/bin/ollama" \
  create model-forge/granite-opencode:lora-v2 -f "$ADAPTER_DIR/Modelfile.gguf"
```

## 4. Declare policy, identity, and the agent role

Add the model to `resources/ollama/model-policy.json` and a matching
`acceleration.claim.profile` step in `resources/ollama/resource.json`, then bind
the live digest:

```bash
python3 resources/ollama/tools/bind_model_identity.py \
  --model model-forge/granite-opencode:lora-v2 \
  --license Apache-2.0 \
  --license-url https://huggingface.co/wangzhang/granite-4.1-8b-abliterated/blob/main/README.md \
  --license-revision 1504002f650e656a0a3789d99574df12e3e94ed0 \
  --lineage base_model:wangzhang/granite-4.1-8b-abliterated:main \
  --obligation "retain the Apache License 2.0 text and notices"
```

The `code.local.finetuned` role names the model and requires
`generate`, `code`, and `tools`. The projection exposes it only after the probe
suite passes.

## 5. Measure and admit

```bash
resource-ollama models probe-tools \
  --model model-forge/granite-opencode:lora-v2 \
  --write-evidence "$HOME/.vrooli/state/harness/evidence.json"

resource-opencode config ensure --check
resource-opencode harness conformance
```

The v2 suite exercises the real surface: exact `write` arguments, an exact
`image-tools ai generate` shell command, tool-result use, error reporting, no
silent retry, and no empty turn. A probe result is digest-bound and expires.

### Behavior gate before promotion

The probe suite is an admission gate, not a quality comparison. Run the
held-out behavior suite against the base and the candidate:

```bash
python3 resources/model-forge/tools/eval_agent_tools.py \
  --suite /tmp/opencode-tool-heldout.jsonl \
  --model huihui_ai/granite4.1-abliterated:8b \
  --out /tmp/eval-base.json

python3 resources/model-forge/tools/eval_agent_tools.py \
  --suite /tmp/opencode-tool-heldout.jsonl \
  --model model-forge/granite-opencode:lora-v2 \
  --out /tmp/eval-v2.json
```

It scores single-call rate, tool-name accuracy, exact required arguments, and
grounded follow-up use. On the first 72-case suite the base model passed 22.2%
of full cases, v2 passed 4.2%, and v3 passed 43.1% with argument fidelity 69.4%
versus 26.4% for the base. v2 was a regression; v3 is the first adapter that
clearly beats the base. Do not promote an adapter that does not beat the base
on this suite. Long real-session behavior remains the weakest family and is the
next measurement target.

## 6. Run it in OpenCode

```bash
opencode run --standalone \
  -m ollama/model-forge/granite-opencode:lora-v2 \
  --agent local \
  --title "local adapter proof" \
  --format json \
  'Remember the word bunny.'
```

Continue the session with `--session <id>`. The verified run answered the
follow-up with the remembered word, then, on a generic image request, called the
`shell` tool and produced a bunny image entirely locally:

```text
TOOL shell completed
INPUT {"command": "image-tools ai generate --prompt \"a fluffy white bunny sitting in a green meadow\" --wait --out /tmp/opencode-local-bunny.png"}
OUTPUT text_to_image succeeded on flux-2-klein-4b/local-gpu ... wrote /tmp/opencode-local-bunny.png
TEXT I generated the bunny image and saved it to `/tmp/opencode-local-bunny.png`.
```

The image is 1024×1024 and the model, the tool, and the diffusion weights are
all local. No cloud call and no cost. The image-tools install floor is 50 GiB,
which leaves room for the 16 GB FLUX.2 klein 4B checkpoint on this host.

The durable proof bundle is
`~/.vrooli/state/harness/proofs/granite-opencode-v2/`: the training receipt,
the v2 probe result, the multi-turn session, the autonomous run transcripts,
the dataset, and both the cloud and local bunny images.

The local model must run under the managed compact agent. Local models are not
projected into the picker while a cloud default is active, because OpenCode's
built-in `build` agent exposes `execute`, `experimental_image_generate` and other
tools that the probe suite did not measure. `resource-opencode local-model
select --role code.local.finetuned` selects the model, projects the
`local-compact` agent, and makes that agent the default in one write. Selecting
the model with `--agent build` bypasses the measured surface and is unsupported.

## What this proves

- The adapter learned the real OpenCode tool names and arguments, not a
  synthetic `write_file`/`generate_image` surface.
- The trainer injects tool schemas and masks assistant tokens, so tool-call
  decisions and final answers are both learned.
- Admission is evidence-driven and digest-bound; the projection cannot expose
  an unmeasured model.
- The model works in a multi-turn OpenCode session and uses image-tools without
  an exact command in the user prompt.
- The same model, under the managed compact agent, generates the image locally
  through FLUX.2 klein 4B with no cloud call.

## Reproducibility and limits

- The base is Apache-2.0; the adapter is a delta and must carry the base
  lineage and obligations.
- Re-run the probe suite after changing the base, adapter, tool schemas, or
  chat template.
- The local image route needs a text-to-image model installed. The image-tools
  install floor is 50 GiB; install `flux-2-klein-4b` (about 16 GB) or let the
  scenario auto-acquire it. On a host without local weights, the same command
  works with `--model openrouter-image --byok` after cost approval.
- The adapter is a tool-use candidate, not a general chat default. The chat
  role remains separate.
- Run it with the compact agent. The full `build` agent exposes tools the probe
  suite did not measure, and selecting the model there is the failure mode this
  path is designed to prevent.
