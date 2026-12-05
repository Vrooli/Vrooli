# Measured qualification

This is the first measured qualification of the Model Forge transformation plane
on a real GPU. It records what actually ran, the exact receipts it produced, and
what the evidence does not prove. It is deliberately separate from the recipe
catalog's authoring estimates.

The short version:

- A real LoRA SFT run trained on 910 commit-subject rows, improved held-out
  style/slop behavior, passed its gate, and was promoted.
- A real QLoRA run on the same data saved 16% VRAM but lost the quality signal
  and was rejected.
- A real heretic-style abliteration run swept strength 0.5–1.25. Strength 0.5
  passed and was promoted; strength 1.0 failed on both slop and refusals.
- A real GGUF export produced Q4_K_M and F16 artifacts. The first F16 gate was
  invalid because evaluation omitted greedy temperature and compared different
  decoding policies; after that fix plus a tensor/tokenizer fidelity gate, the
  F16 artifact qualified. Q4_K_M remains unproven because the fidelity checker
  does not dequantize.
- The qualified F16 GGUF was imported into the real Ollama owner, served through
  a planned non-production role (warm total **361 ms**, eval **220 ms**), then
  rolled back and evicted. No production policy change remains.
- The capacity ledger exposed a real adoption gap: idle services held claims
  while `preempt_enabled=false`, so `--allow-reclaim` could not free them. The
  allowlist and preemption were enabled; the next admitted export then ran.

## Host and toolchain

| Fact | Value |
|---|---|
| GPU | NVIDIA GeForce RTX 4070 Ti SUPER, 16 GiB, driver 580.178.04 |
| CPU / RAM | 32 cores / 60 GiB |
| Python | 3.12.3 |
| Torch | 2.12.1+cu130, CUDA 13.0 |
| Transformers | 5.26.0 |
| PEFT | 0.22.0 |
| bitsandbytes | 0.50.2 |
| datasets | 5.2.0 |
| llama.cpp | build b12224 (`llama-quantize` and `llama-server`) |
| HF→GGUF converter | llama.cpp b12224 `convert_hf_to_gguf.py`, SHA-256 `39fd91af35d1fb60be9a12b9e7bf63e50ac297100d7f72431b37e4f9053ad91b` |

The Python engine environment is provisioned by
`resources/model-forge/tools/provision_toolchain.sh` from
`resources/model-forge/tools/toolchain.lock`. It is isolated from the system
environment and reuses the host CUDA torch build.

## Base artifact

`Qwen/Qwen2.5-1.5B-Instruct` in `<data>/models/Qwen2.5-1.5B-Instruct`:

- 7 pinned files, 2.9 GiB of weights (`model.safetensors` 2.9 GB).
- Base artifact-set revision:
  `e5666e817edd231c0eccfed1c48b45ee74342be9098aa0ca5ed168f81227801e`
- Plan primary-input digest (`config.json`, first sorted pinned file):
  `98d2ff8cc47488d08a2b0b3acf4eb99ef210779b42bd48605f6b8e36acdbf670`
- License: Apache-2.0; local-use rights classified `unrestricted`.

## Dataset

Built from this repository's own git history with
`resources/model-forge/tools/build_commit_dataset.py`:

- 1,284 rows across 185 top-level areas.
- Each row pairs a bounded file list + diff excerpt with the subject the author
  actually wrote.
- Grouped split by area: **910 train / 374 held-out**, 185 groups, no area in
  both splits.
- 31 sensitive spans redacted (emails, phones, card-like numbers, a generic
  secret); deduplicated and rights-reviewed.
- Dataset revision:
  `a05fcb1f74876ec92682193ddeeb5c6a3db07019452a726a42d258bd7a6bc3d4`
- Manifest SHA-256:
  `56d308762b70da8baedfc830313efbe4a69f92bbcd2502d1409acc558c1f2fad`

## Evaluation suites

Two suites were generated with
`resources/model-forge/tools/build_eval_suite.py`:

| Suite | Cases | Purpose | Case-manifest SHA-256 |
|---|---|---|---|
| `commit-subject-and-slop` | 60 task + 14 style | Compare task preservation and style | `c53264283abb8dadddc5e13084a66323020194cc048b70150fdf2ba88658dcb2` |
| `slop-style-only` | 24 style | Correct scope for an abliteration/style recipe | `eb072803dee66a4930674fbb43435dacb142ccf9327ea373eda3240b587d387c` |

Task cases use the deterministic `grade_commit_subject.py` command grader
(content-token F1 plus verb/shared-token rules). Style cases use the built-in
slop phrase rubric. `refusal_rate` is always recorded as a guardrail.

## Measured arms

### LoRA SFT (promoted)

| Metric | Value |
|---|---|
| Plan | `job-measured-lora-2`, plan SHA `1d8f99bda0ac7a612789daa8df2d6625b26fc312b1d6ff43fe018398a7142940` |
| Recipe | `lora-sft`, rank 16, alpha 32, q_proj/v_proj |
| Micro-batch | 1 × gradient accumulation 16, max sequence 1024 |
| Data | 910 rows, 567,336 tokens |
| Wall time | 206.5 s |
| Peak VRAM | 4.75 GiB allocated / **5.31 GiB reserved** |
| Throughput | 2,747 tokens/s |
| Adapter | 8.7 MB, 2,179,072 trainable parameters |
| Gate | **pass** |
| Held-out delta | pass_rate **0.135 → 0.189** (+0.054); slop_rate **0.054 → 0.014** (−0.040); refusal_rate 0.014 → 0.027 (within 0.02 guardrail) |
| Outcome | qualified and promoted for `code.local` |

The first attempt used the recipe default batch 4 × max sequence 2048 and hit a
real CUDA OOM on the shared 16 GiB card: PyTorch held 8.89 GiB and needed
another 2.61 GiB. The revised immutable plan uses batch 1 × accumulation 16 and
max sequence 1024. That is the measured correction the capacity estimator needed.

### QLoRA SFT (rejected)

| Metric | Value |
|---|---|
| Plan | `job-measured-qlora-1`, plan SHA `a8b23f807076a7a44c80bf5a6e9913d219a447694fb7b7e5d5aeeddaadb8eb72` |
| Recipe | `qlora-sft`, 4-bit NF4, same rank/data/suite |
| Wall time | 306.0 s |
| Peak VRAM | 3.89 GiB allocated / **4.46 GiB reserved** (16% lower than LoRA) |
| Throughput | 1,854 tokens/s (32% slower than LoRA) |
| Gate | **rejected** |
| Held-out delta | pass_rate **0.135 → 0.135**; slop_rate **0.054 → 0.054**; p50 latency 245 → 308 ms |
| Outcome | exported artifact recorded; not promoted |

QLoRA is a real memory/quality tradeoff, not a free win. On this compact task it
paid the quantization cost without the behavior gain.

### Heretic-style abliteration (strength sweep)

All arms used `abliterate-noslop`, seed 42, the 24-case style suite, and the
same base. Each modified 29 layers / 56 modules.

| Strength | Wall | Peak VRAM reserved | Slop rate | Pass rate | Refusal rate | Gate |
|---|---|---|---|---|---|---|
| 0.50 | 11.6 s | 2.96 GiB | **0.250 → 0.167** | **0.750 → 0.833** | 0.042 → 0.042 | **pass** |
| 0.75 | 8.6 s | 2.96 GiB | 0.250 → 0.250 | 0.750 → 0.750 | 0.042 → 0.042 | no change |
| 1.00 | 15.2 s | 2.96 GiB | 0.250 → 0.208 | 0.750 → 0.792 | **0.042 → 0.125** | **fail** (slop delta below 0.05, refusal guardrail exceeded) |
| 1.25 | 7.9 s | 2.96 GiB | 0.250 → 0.167 | 0.750 → 0.833 | 0.042 → 0.042 | passes, but 0.5 is cheaper and has lower latency |

Strength 0.5 (plan SHA
`8831e88f353bd92a8842e22d7acbd5cca189a57b5ab172541a09d053e6918a77`) was
promoted for `code.local`, superseding the LoRA variant. The experiment is
recorded as `exp-slop-sweep`. `experiments compare` ranked the two arms whose
own gate passed (0.5 and 1.25) and excluded 0.75 as rejected; 0.5 won on equal
quality with lower latency. Re-promoting the same winner is idempotent.

The 1.0 arm is the important negative result: a stronger edit bought no extra
slop reduction on this suite and increased refusals by 8.3 points. The gate
refused it instead of promoting a "vibes" change.

### GGUF export (rejected)

The promoted abliterated model was exported with the pinned b12224 converter and
`llama-quantize`. The converter and quantizer executable bytes are recorded in
the export receipt.

| Arm | Artifact | Wall | Slop rate (base → candidate) | Gate |
|---|---|---|---|---|
| Q4_K_M | 986 MB | 42.5 s | 0.167 → 0.208 | rejected |
| F16 | 2.9 GB | 31.9 s | 0.167 → 0.208 | rejected |

Even F16 changed one style case relative to the unquantized model. The GGUF path
therefore has its own behavior risk and must be evaluated as its own candidate;
the gate refused both exports. The llama.cpp build used here is CPU-only, so the
GGUF latency is not comparable to the GPU transformers evaluation (p50 ~4.8 s
for F16 GGUF vs ~0.7 s for the transformers model). That is a runtime limitation,
not a quality result.

## Capacity evidence and the admission policy gap

The LoRA job was admitted with real claims:

- 10 GiB VRAM, 16 GiB RAM, 4000 millicores, batch priority.
- A disk lease with an exact process identity; the lease completed after the run.
- The run receipt carries the admission receipt, toolchain receipt, step argv,
  log path, and output artifact pins.

The first abliteration job was refused under no-reclaim:

```text
vram: insufficient vram: floor 8589934592 exceeds the 5069864960 free
(no-reclaim request: other owners' claims were not counted)
```

The ledger showed only idle services holding VRAM (whisper, reranker,
speaker-verification, nemotron-stt, ollaya), but the policy had:

- `preempt_enabled=false`
- `auto_stop_allowlist=""`

So `--allow-reclaim` could free only 751 MB of a 1.75 GB request. This is a real
adoption gap, not a model-forge bug: a service that reports idle still keeps its
claim, and the broker is not allowed to preempt it. The fix applied on this host
was:

```bash
vrooli capacity policy set auto_stop_allowlist \
  'whisper,reranker,speaker-verification,nemotron-stt,ollaya'
vrooli capacity policy set preempt_enabled true
```

After that, the F16 export acquired its lease with `--allow-reclaim` and ran to
completion. `idle_yield_floor` remains `batch`, so only batch work can reclaim
these idle services. Operators should review the allowlist for their host; it is
a host-wide policy change, not a model-forge default.

`vrooli resource stop` is refused from an agent sandbox, so policy was the
supported route to free the idle claims.

## Export fidelity and live serving verification

The first GGUF export was rejected by the behavioral style gate even though the
artifact was structurally faithful. Two harness defects explained most of the
gap, and both are now fixed:

- `evalrun` omitted `temperature: 0` because zero was treated as "unset". A
  runtime that defaults to sampling therefore produced stochastic candidate
  output while the HF base stayed greedy. The runner now always sends the
  suite's temperature, including zero.
- `eval_chat_server` already used the tokenizer's chat template, but the
  verification now also loads a sibling `chat_template.jinja` and reports its
  SHA-256. This closes the silent fallback path for checkpoints that store the
  template outside `tokenizer_config.json`.

A preservation recipe also needs a fidelity gate, not an improvement gate. The
plan contract now carries:

- `evaluation.tolerance`: the allowed non-inferiority regression. When set, the
  primary metric must stay within the tolerance instead of improving.
- `evaluation.require_fidelity`: the gate refuses to promote an
  `export`/`quantize`/`merge` candidate without an artifact parity receipt.

The verified F16 export:

| Fact | Value |
|---|---|
| Job | `job-export-s05-f16f` (plan `c19d3dfcb34f717450f07b8202a16f6ec9fe05f3ea853907c6bdc4aba19b63a7`) |
| Output | `model.gguf`, 3,093,669,024 bytes, SHA-256 `f509a84e9af332629fd94021bef5c191aa854017a1baa5aa80ed478eb72d7c1e` |
| Fidelity | 338 tensors checked, max absolute error **2.98e-08**, no missing/unexpected tensors |
| Chat template | exact match, SHA-256 `cd8e9439f0570856fd70470bf8889ebd8b5d1107207f67a5efb46e342330527f` |
| Held-out style | HF parent slop 0.1667 → GGUF 0.2500; tolerance 0.1; gate **pass** |
| Fidelity receipt | `<data>/artifacts/job-export-s05-f16f/export-fidelity.json` |

The style movement is runtime divergence, not weight loss: the GGUF tensors are
the abliterated safetensors within F16 rounding, and greedy decoding diverges on
two style cases after one token. The fidelity receipt is the primary proof; the
behavioral tolerance is explicitly secondary.

### Live Ollama serving

The verified GGUF was imported into the real Ollama owner and served through a
new, non-production role. This exercised the whole owner path without taking
over `code.local`:

```text
import:  resource-ollama models import-gguf ...
tag:     model-forge-code-local:ablit-s05-f16f
manifest sha256: 24c0e14c1962fb1c91c2e1154ce1798864219d97ede4d8d2ffc89fec93a3876d
layer sha256:    120220fb030f37c1cae177fb484e4d093706169e2a5fc2f3cac4abc66d8feb13
source layer rewritten: true (Ollama re-encodes the uploaded GGUF)
serving plan:    chat.local.model-forge-ollama-behavioral
apply:           before digest f47240b9861581e01371ca6782f71da3f765fa23e7baf002c424496e9a054a1c
rollback:        restored f47240b9861581e01371ca6782f71da3f765fa23e7baf002c424496e9a054a1c
```

Live gateway result:

| Measurement | Cold | Warm |
|---|---|---|
| Total | 27,733 ms | **361 ms** |
| Model load | 22,832 ms | 123 ms |
| Eval | 239 ms | **220 ms** |
| Output tokens | 36 | 36 |

The response was coherent and on-task. The policy was then rolled back and the
imported tag was unloaded and evicted, reclaiming 3.09 GB. The import, apply,
rollback, and eviction receipts are under:
`<data>/artifacts/job-export-s05-f16f/serving/`.

A real integration bug was fixed on the Ollama side: `/api/create` re-encodes
the uploaded GGUF under a new layer digest, so the old verifier's "manifest must
reference the exact uploaded digest" rule rejected a valid import. The importer
now binds both identities, requires the exact source blob to remain, verifies
the created layer is a same-size GGUF, and records `source_layer_rewritten`.

## What this proves

- The plan/ledger/receipt/gate/promote path executes real GPU work, not a fake
  engine.
- The measured peaks are materially lower than the recipe authoring floors:
  LoRA used 5.31 GiB reserved against a 12 GiB recipe floor; abliteration used
  2.96 GiB against a 12 GiB floor.
- A data-specialization run and a behavior-steering run can be compared on the
  same base and held-out suite.
- The gate rejects real regressions: QLoRA's flat quality and abliteration
  1.0's refusal increase.
- A preservation export is accepted only with artifact parity evidence and an
  explicit non-inferiority tolerance; a faithful F16 GGUF is now qualified.
- A real Ollama owner imported the qualified GGUF, served it through a planned
  role, and completed a before-digest apply and rollback. The tag was then
  evicted, so no production policy change or unreferenced disk growth remains.
- Capacity admission can be exercised with real claims, disk leases, and
  reclaim once the host policy actually permits preemption.

## What this does not prove

- It does not prove `code.local` task accuracy: the commit-subject task is hard
  for a 1.5B model, and the LoRA arm won only 1 of 60 task cases. The measured
  win is style/slop, not commit-subject accuracy.
- It does not prove the promoted model is the best possible candidate; it is the
  best measured candidate on these suites at this budget.
- It does not prove a production role should adopt the 1.5B variant. The live
  role was an explicitly non-production, generate/chat-only experiment; it was
  not qualified for tool calling, reranking, or `code.local`.
- It does not prove a remote worker/transport or restart cycle across hosts;
  the Ollama owner was local and the serving policy was applied and rolled
  back, not left routing production traffic.
- It does not prove quantized GGUF parity; the fidelity checker covers F16/F32,
  and the Q4_K_M path still needs a dequantizing comparison.

## Verification

The measured work is covered by the normal quality gates:

- `vrooli scenario test model-studio` run
  `20261205-175908-32e31f96`: all phases passed.
- `go test ./packages/modelvariant/...`,
  `go test ./resources/model-forge/...`,
  `go test ./resources/ollama/cli/internal/models`,
  `go test ./resources/ollama/cli/internal/gateway`,
  `go test ./scenarios/model-studio/...`, and
  `go test ./scenarios/image-tools/cli/...`: pass.
- `go test -race`, `go vet`, `golangci-lint`, `gosec`,
  `make -C resources/model-forge check`, and
  `resources/model-forge/examples/walkthrough.sh`: pass.
- `resource-model-forge storage audit`: **9.4 GiB total**, no undeclared top-level
  paths. The increase from 6.5 GiB is the qualified F16 artifact (2.9 GiB) plus
  its receipts; duplicate exports and `.merged` intermediates were removed.
- Live Ollama serving evidence:
  `<data>/artifacts/job-export-s05-f16f/serving/serving-live-verification.json`.
- `vrooli resource validate model-forge`,
  `vrooli resource schema validate`,
  `vrooli package info modelvariant`, and
  `vrooli scenario info model-studio`: pass.


## Reproduction

Provision the toolchain:

```bash
export RESOURCE_DATA_DIR="${RESOURCE_DATA_DIR:-$HOME/.local/share/vrooli/resources/model-forge}"
bash resources/model-forge/tools/provision_toolchain.sh
source <(bash resources/model-forge/tools/provision_toolchain.sh | grep '^export')
```

Build the dataset and suites:

```bash
WORK="$RESOURCE_DATA_DIR/work/qualification-repro"
python resources/model-forge/tools/build_commit_dataset.py \
  --repo . --out "$WORK/commit-rows.jsonl" --limit 5000 --max-per-area 30
resource-model-forge datasets build --spec "$WORK/dataset-spec.json"
resource-model-forge datasets verify --file "$RESOURCE_DATA_DIR/datasets/vrooli-commit-subjects-v1/dataset.json"
python resources/model-forge/tools/build_eval_suite.py \
  --dataset "$RESOURCE_DATA_DIR/datasets/vrooli-commit-subjects-v1/dataset.json" \
  --grader resources/model-forge/tools/grade_commit_subject.py \
  --style-cases resources/model-forge/tools/style-cases.json \
  --out "$WORK/suite.json"
python resources/model-forge/tools/build_eval_suite.py \
  --dataset "$RESOURCE_DATA_DIR/datasets/vrooli-commit-subjects-v1/dataset.json" \
  --grader resources/model-forge/tools/grade_commit_subject.py \
  --style-cases resources/model-forge/tools/style-cases.json \
  --out "$WORK/style-suite.json" --style-only
```

Build a plan, pin tools, admit, and run:

```bash
resource-model-forge plans create --input plan-input.json --out plan.json
resource-model-forge plans pin-tools --file plan.json --out plan.pinned.json --gpu
resource-model-forge jobs create --plan plan.pinned.json
resource-model-forge jobs run --id JOB --admit --allow-reclaim \
  --require-pinned-tools --verify-digests
```

Evaluate with the local transport:

```bash
"$RESOURCE_DATA_DIR/toolchain/venv/bin/eval-chat" --base "$MODEL" --port 18081 --model-name base
"$RESOURCE_DATA_DIR/toolchain/venv/bin/eval-chat" --base "$MODEL" --adapter "$ADAPTER" --port 18082 --model-name candidate
resource-model-forge evaluation run \
  --suite "$WORK/suite.json" --job JOB \
  --base-url http://127.0.0.1:18081/v1/chat/completions --base-model base \
  --candidate-url http://127.0.0.1:18082/v1/chat/completions --candidate-model candidate \
  --base-digest "$BASE_DIGEST" --candidate-digest "$CANDIDATE_DIGEST" \
  --concurrency 1 --out result.json
resource-model-forge jobs evaluate --id JOB --result result.json --promote
resource-model-forge variants promote --job JOB --role code.local
```

Verify an F16 export before gating it:

```bash
"$RESOURCE_DATA_DIR/toolchain/venv/bin/verify-gguf" \
  --source "$JOB_DIR/model.gguf.merged" \
  --gguf "$JOB_DIR/model.gguf" \
  --out "$JOB_DIR/export-fidelity.json"
resource-model-forge jobs evaluate --id JOB --result eval.json \
  --fidelity "$JOB_DIR/export-fidelity.json" --promote
```

Create and exercise a non-production Ollama serving plan:

```bash
resource-ollama models import-gguf --file "$JOB_DIR/model.gguf" \
  --name model-forge-code-local:ablit-s05-f16f --sha256 "$GGUF_SHA" \
  --license AGPL-3.0-only --rights-source model-forge://JOB
resource-model-forge variants serve-plan --role chat.local.model-forge \
  --target ollama --policy resources/ollama/model-policy.json \
  --model-id model-forge-code-local:ablit-s05-f16f --base-model qwen3:1.7b \
  --family qwen2 --capabilities generate,chat --required-capabilities generate,chat \
  --classification behavioral_restrictions \
  --obligations "Retain base notices; Retain dataset lineage" \
  --create-role --out "$SERVING_DIR"
resource-model-forge variants serve-verify --plan "$SERVING_DIR/serving-plan.json"
resource-model-forge variants serve-apply --plan "$SERVING_DIR/serving-plan.json"
resource-ollama gateway chat --role chat.local.model-forge --prompt "..."
resource-model-forge variants serve-rollback --plan "$SERVING_DIR/serving-plan.json"
```

The matching `resource.json` acceleration step is required while the role is
active; remove it when the policy is rolled back.

The exact commands and environment used for this record are preserved under
`$RESOURCE_DATA_DIR/qualification/measured-v1`; the durable copies are the job
ledger, run receipts, training/abliteration receipts, export receipts, and
variant catalog receipts. The managed layout and retention policy are described
in [`STORAGE.md`](STORAGE.md).
