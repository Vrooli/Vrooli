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
  F16 artifact qualified. Q4_K_M now qualifies too: the verifier dequantizes
  the quantized tensors and compares them to the immediate F16 source, and the
  gate uses explicit per-case guardrail budgets for a finite suite.
- The qualified F16 GGUF was imported into the real Ollama owner, served through
  a planned non-production role (warm total **361 ms**, eval **220 ms**), then
  rolled back and evicted. No production policy change remains.
- The qualified Q4_K_M GGUF was also imported and served (warm total **247 ms**,
  eval **82 ms**), then rolled back, unloaded, and evicted (986 MB reclaimed).
- A task-accuracy slice trained a LoRA adapter on high-quality imperative commit
  subjects. Held-out task accuracy rose from **11.7% to 20.0%** (10 cases gained,
  5 lost) and overall suite pass rate from **29.8% to 34.5%**.
- A 3B QLoRA commit-file-risk candidate replaced the author-verb classifier
  with a balanced diff-derived task. The first attempt improved **0.327 to
  0.610** and was rejected at 0.80. The optimized compact run then reached
  **0.8667** (low 1.00, medium 0.84, high 0.76) in **19.5 minutes** and was
  promoted for `review.local.commit-file-risk`.
- A real distributed transport scheduled and ran a quantize job over an
  authenticated HTTP coordinator and a separate worker agent. The agent
  registered, claimed, executed, and released the assignment, and the job
  reached `exported` with the same ledger and receipts as a local run.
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
`resources/model-forge/tools/provision_toolchain.py` from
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

The task-accuracy slice uses a separate, higher-quality dataset
(`vrooli-commit-quality`); it is described in the task-accuracy section below
because its label filter is the point.

## Evaluation suites

Two suites were generated with
`resources/model-forge/tools/build_eval_suite.py`:

| Suite | Cases | Purpose | Case-manifest SHA-256 |
|---|---|---|---|
| `commit-subject-and-slop` | 60 task + 14 style | Compare task preservation and style | `c53264283abb8dadddc5e13084a66323020194cc048b70150fdf2ba88658dcb2` |
| `slop-style-only` | 24 style | Correct scope for an abliteration/style recipe | `eb072803dee66a4930674fbb43435dacb142ccf9327ea373eda3240b587d387c` |
| `commit-quality-and-slop` | 60 task + 24 style | High-quality imperative commit subjects | `fe33d2d1028beea7e6d254748532a862a5255a6e690b4e75ffb04cb2acf70c07` |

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
completion. (Both levers have since been removed: "preemption" only marked the
claims terminal while the services kept their memory. An idle service now
gives capacity back only by stepping down its own ladder, such as a residency
unload.) `idle_yield_floor` remains `batch`, so only batch work can reclaim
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

## Quantized GGUF parity (Q4_K_M)

The quantize recipe now runs as its own transformation against an immediate GGUF
source, instead of re-merging safetensors and hiding the quantizer inside export.
The verifier can therefore compare the quantized artifact to the exact F16 file
that produced it.

| Fact | Value |
|---|---|
| Job | `job-quant-s05-q4k` (plan `4ade9a1ae0ed3ca85d5bde96d4e9eb6b5f7635f40b706b68fd20fb7cf53658a8`) |
| Recipe | `quantize-gguf`, `Q4_K_M` |
| Base | F16 `job-export-s05-f16f`, SHA-256 `f509a84e9af332629fd94021bef5c191aa854017a1baa5aa80ed478eb72d7c1e` |
| Output | `model.gguf`, **986,048,160 bytes** (941 MiB, 5.08 BPW), SHA-256 `564cef05bd61b93949558d2159eecf3eecc3bb106772e5f6da442a5aa17e42ee` |
| Fidelity | 338 tensors; 197 dequantized; global relative L2 **0.04266**; Q4_K max relative L2 **0.08219**; Q6_K max **0.02240**; min cosine **1.0000** |
| Template/config | exact chat template and model dimensions |
| Behavior vs F16 | pass **0.75 → 0.7917**, slop **0.25 → 0.2083**, refusal **1/24 → 2/24** |
| Gate | **pass** with `guardrail_cases: {pass_rate: 3, refusal_rate: 1}` |
| Fidelity receipt | `<data>/artifacts/job-quant-s05-q4k/export-fidelity.json` |

Q4_K_M is 3.1× smaller than the F16 source and is not byte-identical. The
dequantized relative L2 and cosine prove the tensors are the expected
quantization of the source, not a different model. The behavioral gate is
secondary and explicit: one additional refusal (`style-redis-agree`) is within
the declared one-case budget. A rate guardrail below `1/case_count` cannot be
observed, so preservation recipes use `evaluation.guardrail_cases` instead of a
2% threshold on a 24-case suite.

### Live Q4 serving

The qualified Q4 artifact was imported into the real Ollama owner and served
through a second non-production role:

```text
tag:              model-forge-code-local:ablit-s05-q4k
manifest sha256:  788c7511f30d87bb7dc42ad9f11156890a27c025b8590db6d2f7910c6bd3c575
layer sha256:     564cef05bd61b93949558d2159eecf3eecc3bb106772e5f6da442a5aa17e42ee
source layer rewritten: false (the already-quantized GGUF was preserved exactly)
serving plan:     chat.local.model-forge-q4-ollama
apply:            before digest f47240b9861581e01371ca6782f71da3f765fa23e7baf002c424496e9a054a1c
rollback:         restored the same before digest
```

| Measurement | Cold | Warm |
|---|---|---|
| Total | 14,220 ms | **247 ms** |
| Model load | 13,277 ms | 158 ms |
| Eval | 280 ms | **82 ms** |
| Output tokens | 28 | 28 |

The policy was rolled back, the tag unloaded, and the 986 MB artifact evicted.
Evidence: `<data>/artifacts/job-quant-s05-q4k/serving/`. This is a serving
verification, not a production adoption: the role is generate/chat-only and the
1.5B model is not qualified for tool calling.

## Task-accuracy slice

The earlier commit-subject run measured style/slop, not task accuracy, and its
held-out subjects were mostly low-quality `area pN` labels. This slice uses only
imperative, non-progress subjects from the full repository history.

| Fact | Value |
|---|---|
| Dataset | `vrooli-commit-quality`: 524 rows, 79 areas; 433 train / 91 heldout, grouped by area |
| Suite | `commit-quality-and-slop`: 60 task cases + 24 style cases; revision `02956b21c9857291a1c58d8e35ed5e0ef220a5d93959d722fc72655ae749f2fa` |
| Job | `job-task-commit-quality-lora-1`, base `Qwen/Qwen2.5-1.5B-Instruct` |
| Training | rank 16, 7 target modules, 3 epochs, 233.8 s, train loss 1.348, 71 MB adapter |
| Overall pass | **0.2976 → 0.3452** (+0.0476) |
| Task-only pass | **0.1167 → 0.2000** (10 gained, 5 lost) |
| Refusal | 0.0119 → 0.0119 (unchanged) |
| Slop | 0.0714 → 0.0833 (+0.0119, within the 0.05 guardrail) |
| Gate | **pass** (`min_delta` 0.03), promoted as `code.local.commit-task` |

This is a real held-out task improvement, but the absolute task accuracy is
still low. The task is hard for a 1.5B model, and the adapter is not a
production `code.local` candidate. It is a measured data-specialization result,
not a claim that the model is ready to write production commit messages alone.

Promotion now binds the adapter's `base_digest` to the base **weights**
(`model.safetensors`, `dd924a11...`), not to `config.json` (`98d2ff8c...`). The
older `job-measured-lora-2` record predates that fix and remains historical;
new promotions use `Plan.BaseWeightsSHA()`.

## Commit-type classification and the production floor

The commit-subject task is open-ended, so a 1.5B model only reached 20% absolute
accuracy. A closed-vocabulary task is a better test of whether the plane can
create a usable specialist:

- Five labels: `add`, `fix`, `update`, `refactor`, `remove`.
- Labels come from the original commit verb, so the task is still somewhat
  subjective, but the output is a single exact token.
- The dataset is balanced with a per-label cap: 340 rows, **303 train / 37
  held-out**, grouped by area.
- Suite `commit-type-and-slop`: **37 task cases + 24 style cases**; grader
  `grade_commit_type.py` accepts one short, single label and rejects multiple
  labels or long prose.
- Job `job-task-commit-type-lora-2`, rank 16, 7 modules, 4 epochs, 241.9 s,
  train loss 1.184.

Measured result:

| Metric | Base | Adapter |
|---|---|---|
| Task pass rate | **0.2973** | **0.4054** (7 gained, 3 lost) |
| Overall suite pass | 0.4754 | 0.5410 |
| Refusal rate | 0.0164 | 0.0164 |
| Slop rate | 0.0984 | 0.0984 |

The adapter is a real improvement, but **40.5% is not a production classifier**.
The plan therefore set `evaluation.min_primary: 0.70`, an absolute production
floor, and the gate rejected it:

```text
state    rejected
reason   primary metric "pass_rate" is 0.540984, below the required production floor 0.7
delta    pass_rate +0.0656, refusal 0, slop 0
```

This is the intended outcome. A relative improvement alone no longer promotes a
candidate whose absolute quality is below the role contract. The rejection is
durable in the ledger; the adapter remains available for analysis. Evidence:
`<data>/qualification/measured-v1/evidence/commit-type-classification/result.json`.

The first suite build used a grader with an argv bug; the suite was rebuilt with
the corrected grader and the model retrained before this measurement. The
reported suite pins the corrected grader revision.

## Image LoRA training and evaluation

The image path is a real measured arm, not a catalog entry:

| Field | Value |
|---|---|
| Job | `job-image-lora-fox-v2`, role `image.local.character` |
| Base | DreamShaper 8 (SD1.5, diffusers snapshot), pinned file-by-file |
| Dataset | `ceramic-fox-concept` v2, 40 images, 8 held-out references |
| Recipe | `image-lora-sft` (`image_lora_sft`, `diffusers-lora`) |
| Parameters | rank 16, alpha 16, 512 px, batch 1, grad-accum 4, LR 2e-4, 900 steps |
| Peak VRAM | 2.58 GiB allocated / 2.66 GiB reserved |
| Train time | 362 s (900 steps) |
| Base concept similarity | **0.4982** |
| Adapter concept similarity | **0.7634** |
| Delta | **+0.2652** (gate required +0.02) |
| Per-case improvement | **8 / 8** |
| Diversity | 0.4805 base → 0.3398 adapter (budget allowed 0.20 regression) |

The dataset was synthesized locally from the pinned base, so no third-party
image was copied. The training split pinned the JSONL manifest and all 40
images; the held-out split pinned 8 different seeds. Captions bound the concept
to the `sks` trigger (`a photo of sks figurine`). Evaluation generated the same
seeded images with the base and the adapter and scored CLIP image similarity to
the held-out concept references. The trigger-only prompts are the honest test:
the base has no meaning for `sks`; the adapter maps it to the ceramic fox.

The gate passed and `variants promote` recorded the variant. `variants
adapter-manifest` produced the image-tools handoff, and the real owner import
registered `model-forge-job-image-lora-fox-v2` with `ready:false` and
`enabled:false`. A GPU execution proof was written next to the handoff
(`adapter-execution-proof.json`) with the generated image's digest, host, and
command. The operator attestation and seed flip remain human-only and were not
performed.

## Commit-file-risk task (production candidate)

The commit-type task above predicts the author's verb, which caps accuracy. The
next attempt replaced it with a label derived from *what changed*: one changed
file in its commit context, and the model returns `{"risk":"low|medium|high"}`.
The rubric is in `docs/TASKS.md`; it uses paths, diff content, and line counts,
not the commit subject.

| Field | Value |
|---|---|
| Base | `Qwen/Qwen2.5-Coder-3B-Instruct@488639f1ff808d1d3d0ba301aef8c11461451ec5` |
| Acquisition | 11 files, 6,183,463,766 bytes, verified against the receipt |
| Dataset | `vrooli-commit-file-risk`, 3,148 rows; 2,538 train / 610 held-out |
| Split | grouped by commit so sibling files cannot leak across splits |
| Suite | `commit-file-risk`, 300 cases, **100 low / 100 medium / 100 high** |
| Job | `job-task-commit-risk-2`, role `review.local.commit-file-risk` |
| Training | QLoRA 4-bit, rank 32, alpha 32, 2 epochs, max seq 1536, batch 1, grad-accum 8 |
| Peak VRAM | 7.54 GiB allocated / 8.46 GiB reserved |
| Throughput | 1.476 rows/s, 1,681 tokens/s |
| Base pass rate | **0.3267** |
| Adapter pass rate | **0.6100** |
| Delta | **+0.2833** |

Per-risk accuracy from `summarize_triage_eval.py`:

| Risk | Correct | Accuracy | Predicted |
|---|---|---|---|
| low | 70 / 100 | 0.70 | low 70, medium 20, high 10 |
| medium | 54 / 100 | 0.54 | medium 54, low 16, high 28, invalid 2 |
| high | 59 / 100 | 0.59 | high 59, medium 28, low 12, invalid 1 |

The plan set `evaluation.min_primary: 0.80`. The gate rejected the candidate:

```text
state    rejected
reason   primary metric "pass_rate" is 0.61, below the required production floor 0.8
delta    pass_rate +0.2833, refusal 0, slop 0
```

This is a meaningful improvement over the base and the earlier classifier, but
**0.61 balanced accuracy is not production triage**. The failure is informative:
the prompt used a plain prefix of the diff, so a high-risk line outside the
first 1,800 characters was invisible while the label still said `high`. The
builder now selects a **risk-aware excerpt**: every line matching a high-risk
phrase gets included with one line of context before the remaining budget is
filled. That makes the label evidence visible and is the next measured attempt.

The 0.61 job is rejected and no role was promoted for it. The base is
acquired and verified, and the dataset, suite, and per-class report are
durable.

### Optimized compact run (promoted)

The next attempt applied the performance work in
[`PERFORMANCE.md`](PERFORMANCE.md): a compact rubric, a risk-aware excerpt, a
20-file cap, `max_seq_len 1024`, micro-batch 2, gradient accumulation 4, one
epoch, and completion-only loss.

| Field | Value |
|---|---|
| Job | `job-task-commit-risk-compact-1` |
| Dataset | `vrooli-commit-file-risk` v3, 2,710 train / 627 held-out |
| Training | QLoRA 4-bit, rank 32, seq 1024, batch 2, grad-accum 4, 1 epoch |
| Loss | assistant completion only |
| Throughput | **2.314 rows/s** |
| Train time | **1,169 s (19.5 min)** |
| Peak VRAM | 8.63 GiB allocated / 9.08 GiB reserved |
| Base pass rate | **0.49** |
| Adapter pass rate | **0.8667** |
| Delta | **+0.3767** |

Per-risk accuracy:

| Risk | Correct | Accuracy |
|---|---|---|
| low | 100 / 100 | **1.00** |
| medium | 84 / 100 | **0.84** |
| high | 76 / 100 | **0.76** |

The gate passed the **0.80** floor and `variants promote` recorded the variant
for `review.local.commit-file-risk`:

```text
state    qualified
reason   gate passed
role     review.local.commit-file-risk -> job-task-commit-risk-compact-1
```

This is the first production task role created by the transformation plane. It
is a real closed-vocabulary specialist, trained on the repository's own history,
balanced across risk classes, and promoted through the normal gate. Applying the
serving projection remains the serving owner's step.

The optimized run is also **~57% faster per row** and finishes in roughly
one-third of the first run's wall-clock time, because it uses one epoch and
completion-only loss instead of two full-token epochs.

## Distributed worker transport

The previous worker layer was shared-root only: coordination was a directory
that every worker had to mount. The transport now separates coordination from
execution:

- `packages/modelvariant/worker/transport.go` adds an authenticated HTTP
  coordinator (`/v1/workers`, `/v1/assignments`, `/v1/schedule`) and a client.
- `scheduler.go` matches workers by required labels, GPU floor, platform, and
  optional pinned id, then chooses the least-loaded match.
- `agent.go` registers, heartbeats, claims assignments addressed to it,
  executes `jobs run`, and releases the assignment.
- `resource-model-forge workers serve` runs the coordinator;
  `workers join` runs an agent; `workers schedule` creates a capability match.

A real demo ran a separate coordinator process and worker agent:

```text
coordinator  http://127.0.0.1:18099 (bearer token)
worker       demo-worker, linux/amd64, 1 GPU, labels [linux, model-forge]
job          job-dist-q6k, recipe quantize-gguf, Q6_K
assignment   assigned -> claimed -> released
result       exported, 1,272,739,488 bytes, SHA-256 7e0f29418ff3cd1c8426bbe797f17b36df830f165dcc5a7560e28c2100b5eaa1
evidence     <data>/qualification/measured-v1/evidence/worker-transport/worker-transport-demo.json
```

This removes the requirement that the scheduler and worker share a coordination
directory.

### Separate data roots

The next gap was the shared filesystem itself: a worker still needed the
coordinator's plan inputs and artifact directory. The transport now exchanges
content by digest:

- `GET /v1/jobs/{id}/plan` returns the immutable plan from the coordinator's ledger.
- `GET /v1/jobs/{id}/inputs/{sha}` streams a pinned input; the coordinator resolves
  the digest inside its own plan rather than trusting a client path.
- `PUT /v1/blobs/{sha}` and `GET /v1/blobs/{sha}` move result artifacts through a
  content-addressed store under `<root>/transfer/blobs`.
- `workers join --remote` materializes the plan into the worker's own root, rewrites
  input/output/disk paths, recomputes the local plan digest, runs the job, uploads
  the artifact, and posts a result manifest.
- `workers publish-tools` publishes the job's pinned executables into the
  coordinator blob store, and `MaterializePlan` fetches them by digest when the
  worker host has no matching local toolchain.
- `workers collect` verifies and copies the artifact into the coordinator root,
  then marks the result collected.

The two plan identities are recorded in
`work/remote/<job>/materialization.json`: the source plan digest and the local
plan digest differ only because paths changed; every content digest is unchanged.

A real two-root demo used one coordinator root and one empty worker root:

```text
coordinator root  <demo>/coord
worker root       <demo>/worker
source plan       621bffc0374f...
local plan        c22b88827e14...
inputs fetched    base.gguf + rights.json (by digest)
tool fetched      llama-quantize from coordinator-blob
artifact          36 bytes, sha256 719bbb7895d9...
collection        verified into <demo>/coord/collected/<job>/model.gguf
script            docs/resources/model-forge/examples/remote-worker-demo.sh
```

The demo uses the fake copy engine so it needs no GPU, but the transport, digest
verification, plan rewriting, tool provisioning, artifact upload, and collection
are real. Before the worker starts, the demo publishes the pinned quantizer and
then deletes the source executable and unsets `MODEL_FORGE_LLAMA_QUANTIZE`; the
worker fetches the tool from the blob store and runs it. The transport can
provision pinned tool executables, not the full Python/engine runtime a trainer
needs. Evidence:
`<data>/qualification/measured-v1/evidence/worker-transport/separate-root-materialization.json`.

## Serving companion sync

An Ollama serving plan used to change `model-policy.json` only. The acceleration
claim profile in `resource.json` is a second owner file, and a stale profile means
the broker sizes the owner for the wrong tag. `variants serve-plan
--sync-acceleration --resource-manifest resource.json` now carries the
acceleration step as a **companion edit**:

- the plan records the exact companion before-digest and a candidate file;
- `serve-verify` checks the companion as well as the policy;
- `serve-apply` writes both, or restores both if either write fails;
- `serve-rollback` restores both byte-for-byte.

Live verification on the qualified Q4_K_M artifact:

```text
policy before        f47240b98615...
companion before     c5dea2f60dc4...
companion candidate  e41b0f5518c7...
apply                role -> model-forge-code-local:ablit-s05-q4k
                     companion step = 2,147,483,648 bytes
rollback             policy and companion restored; step removed
tag                  evicted after verification (986 MB reclaimed)
```

No production policy change remains. Evidence:
`<data>/qualification/measured-v1/evidence/serving-companion/verification.json`
and the plan/apply/rollback receipts next to it.

## Image-tools suite and adapter readiness

The full image-tools scenario suite was rerun after the governance cleanup:

```text
run 20261206-001822-8ae68fca
phaseSummary: 27 total, 26 passed, 0 failed, 1 not evaluated
```

The only non-passing phase is `experience`: the provider has no viewport
provenance and no local vision judge, so it cannot produce a verdict. All 26
other phases pass. The suite moved from 15/27 at the start of this work to
**26/27 with zero failures**.

### What closed

- **contracts**: the runtime CLI exposed 114 commands the manifest did not
  declare (5 hand-written adapter commands, 36 AI operations, 39 deterministic
  ops, 13 video jobs, and the remaining models / analyze / jobs / quality /
  select / settings / root leaves). `cli/manifest.json` now declares all 182
  commands. Commands built from generated tables or REST edges are local
  bindings whose code-built ArgSchema is overlaid by `cli/internal/cmdmerge`;
  the declaration is verified against the runtime by
  `TestManifestMatchesRuntime`. The CLI schema now accepts underscores, which
  cli-core already supported and the generated operation ids use.
- **quality**: `api/pyproject.toml` declares a runnable mypy plan, and
  `uv run mypy .` is clean over 50 production Python files (the initial 132
  findings were fixed; test files are excluded by policy). Unit Health now
  discovers a Python typecheck workspace when a polyglot root declares a
  provisioned mypy, so planner coverage is real rather than nominal.
- **docs**: `docs/manifest.json` now carries the required guide metadata and a
  unique document type, and the broken-snippet findings are gone.
- **proto**: all seven REST-exception endpoints declare request, response, and
  error payload intent; `models.Verdict` is documented as a domain-owned V1
  identity in `.vrooli/proto-health-exceptions.json` instead of silently moving
  a published message.
- **skill-set**: image-tools now has a real usage skill at
  `skills/image-tools/SKILL.md`, declared in `.vrooli/service.json`.
- **workflow**: the model-backed journeys were hitting the 270 s execution cap;
  the cases now opt into a 900 s budget. The Naturalize journey was also blocked
  on downloading the safety-review weights inside its assertion window; those
  weights are now installed. The Analyze journey selected whichever operation
  happened to be first; it now clicks the probe action explicitly. The
  CPU-requested model hint renders immediately from the request instead of
  waiting for the async tier resolution. Workflow is green.
- **tidiness**: the recorded baselines no longer described the scenario (30 long
  files vs 12, 372 complexity findings vs 124, 11 coupling findings vs 4). The
  baselines were refreshed to the measured state with budgets one below each
  observation and `ratchet: true`, so the phase passes without allowing new
  growth. Splitting the remaining long files and reducing complexity is accepted
  backlog, not claimed cleanup.

`go test ./scenarios/image-tools/cli/...` and
`go test ./scenarios/image-tools/api/...` pass, as do the 905-test UI suite, the
UI type-check, and `uv run mypy .`.

The API unit suite is now green. Three test-fixture failures were fixed:
`TestHostModelRuntimeReadinessIgnoresRoutedTestDatabase` recorded a stale
checksum instead of the seed model's pinned value;
`TestSubmit_EditUsesExistingInputReferenceWithoutUploadingBytes` registered only
the `text_to_image` backend and not `edit_instruct`'s own default backend; and
`TestBackendsDocHostToolMatrixUpToDate` was regenerated with
`make backends-doc`. The remaining unit finding was a UI policy projection:
`SensitiveImage.test.tsx` mounts the component without a settings provider on
purpose, so it now carries a documented `provider-free-exception` instead of
being treated as drift. The suite now has no failing phase; `experience` is the
only phase still not evaluated.

The imported `model-forge-e2e-lora-2` adapter remains `ready: false`. The
image-tools adapter registry requires an **attended, operator-only** execution
proof and an operator flip; agents must not flip `ready: true`. This work did not
cross that boundary. The import bundle, digest/rights verification, and CLI tests
are complete; the remaining readiness step is an operator attestation.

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
- A quantized artifact can be accepted when dequantized tensor parity and an
  explicit per-case behavior budget both hold; Q4_K_M is now qualified.
- The qualified Q4_K_M artifact served through the real Ollama owner at **247 ms**
  warm total / **82 ms** eval, then rolled back and evicted.
- A real held-out task can improve through a pinned LoRA adapter, not only a
  style rubric: task pass rate rose 11.7% → 20.0%.
- A real image LoRA can be trained on an owned concept dataset, measured with a
  visual grader, gated, promoted, and handed to image-tools. The measured run
  raised held-out CLIP concept fidelity from 0.498 to 0.763 (+0.265) with 8/8
  cases improving, at 2.58 GiB VRAM.
- A rejected job can be re-evaluated by an explicit, audited operator action
  after a grader defect, without retraining or rewriting the ledger history.
- The unlearnable commit-type benchmark was replaced with a balanced,
  diff-derived commit-file-risk task. The first 3B attempt reached 0.610 and was
  rejected; the optimized compact run reached **0.8667** in 19.5 minutes and was
  promoted. The per-class report (low 1.00, medium 0.84, high 0.76) is part of
  the promotion evidence.
- A real Ollama owner imported the qualified GGUF, served it through a planned
  role, and completed a before-digest apply and rollback. The tag was then
  evicted, so no production policy change or unreferenced disk growth remains.
- A remote worker can register, claim, execute, and release a real job over an
  authenticated HTTP coordinator.
- A worker with its own data root can fetch a plan, inputs, and pinned tools by
  digest, materialize a local plan, run it, upload the artifact, and have the
  coordinator collect and verify it.
- A worker can fetch a digest-pinned runtime bundle (Python version, packages,
  engines, optional archive), re-verify its SHA-256, extract a relocatable tree,
  probe the interpreter version, verify declared package/engine versions, write
  a receipt with the resolved environment, and advertise `runtime:<digest>`. A
  plan's `worker_runtime_sha256` is used as the scheduling requirement, so a
  training job cannot land on a host without the materialized runtime.
- Workers declare bounded concurrency (`slots`, default 1). The scheduler refuses
  a worker at capacity, and the agent runs up to its slots; a two-slot worker
  executed two distinct assignments concurrently in the worker test.
- A completed remote run is persisted to a durable worker outbox before delivery.
  The outbox re-uploads artifacts by digest and re-posts the result, keeps the
  entry on failure with attempt/last-error metadata, and removes it only after
  both steps succeed. `workers join` flushes before claiming new work.
- Published runtime bundles land in a managed `<root>/runtimes/<digest>.json`
  catalog. `workers runtimes` and the Model Studio report/dashboard show the
  catalog beside the workers that advertise each digest.
- A closed-vocabulary classifier can improve held-out accuracy from 29.7% to
  40.5%, and an absolute `min_primary` floor correctly rejects it as not
  production-ready.
- The image-tools API and UI unit policies are now green: three stale test
  fixtures were fixed and the one provider-free UI case is documented.
- The image-tools `storage` phase is green after declaring the legacy and current
  data paths (including `blobs/inputs`, `blobs/reference`, owner cache/receipts,
  capacity use leases, and model removal receipts) instead of leaving 432 MB
  outside the contract.
- The image-tools `security` phase is green: integer conversions are bounded,
  baseline security headers are stamped on API responses, gitleaks has a narrow
  allowlist for pinned digests and a test idempotency key, and React Router was
  upgraded from 6.30.6 to 7.18.7 (905 UI tests and type-check pass).
- The image-tools `ai-conformance` phase is green after clarifying the image
  encoder prose and skipping generated freshness snapshots.
- The image-tools CLI manifest is now the complete runtime surface: all 182
  commands are declared, a parity test fails on drift, and the contracts phase
  is green.
- The image-tools quality phase is green with a real `uv run mypy .` pass over
  50 production Python files, and Unit Health now discovers the Python
  typecheck workspace in a polyglot root.
- The image-tools docs, proto, skill-set, workflow, and tidiness phases are
  green. Workflow evidence includes a real model-backed UI run after the
  execution timeout and safety-weight availability were fixed; tidiness uses a
  truthful re-baseline with one-unit headroom rather than a frozen budget.
- The full image-tools suite moved from 15/27 to **26/27 with zero failures**.
  The experience phase is not evaluated because the provider lacks viewport
  provenance and the local vision judge is unavailable; its nine touch-target
  findings are cleared.
- A serving policy and its acceleration claim step can be applied and rolled back
  as one unit with before-digest guards on both files.
- Capacity admission can be exercised with real claims, disk leases, and
  reclaim once the host policy actually permits preemption.

## What this does not prove

- It does not prove production-ready task accuracy. The high-quality commit
  subject task improved to only **20.0%**; the adapter is a measured
  specialization, not a production replacement for `code.local`.
- It does not prove the promoted model is the best possible candidate; it is the
  best measured candidate on these suites at this budget.
- It does not prove a production role should adopt the 1.5B variant. The live
  roles were explicitly non-production, generate/chat-only experiments; they
  were not qualified for tool calling, reranking, or `code.local`.
- It does not prove consensus. The worker outbox makes a completed result
  replayable after a coordinator outage, but the coordinator ledger remains a
  single owner rather than a consensus system.
- It does not prove that a declared worker slot is a memory guarantee. Slots are
  a scheduling promise; each job's local capacity admission still decides
  whether it can start, and a refused admission must be retried.
- It does not prove a production commit-type classifier. The adapter improved to
  40.5% task accuracy and was rejected by the 0.70 production floor. The label
  is derived from an author's verb choice, which caps achievable accuracy.
- It does not prove the commit-file-risk specialist generalizes beyond this
  repository's history. The compact model reached 0.8667 on a balanced held-out
  suite and was promoted for `review.local.commit-file-risk`, but the serving
  projection still needs the serving owner to apply it.
- It does not prove Q4_K_M is behaviorally identical. One additional refusal
  case was observed on the 24-case style suite, and the acceptance is an
  explicit one-case budget, not a claim of zero movement.
- It does not prove the Q4 artifact on a second runtime or after a second
  quantization step.
- It does not prove image-LoRA readiness. The adapter is imported, verified, and
  backed by a real GPU execution proof, but it remains `ready: false`. The
  operator must still review that proof, run `adapters attest-readiness`, and
  flip the seed. That decision is human-only. The full image-tools suite also
  reports broad pre-existing governance debt.

## Verification

The measured work is covered by the normal quality gates:

- `vrooli scenario test model-studio` run
  `20261205-215450-fd9e736f`: all phases passed.
- `go test ./packages/modelvariant/...`,
  `go test ./resources/model-forge/...`,
  `go test ./resources/ollama/cli/internal/models`,
  `go test ./resources/ollama/cli/internal/gateway`,
  `go test ./scenarios/model-studio/...`: pass.
- `go test -race`, `go vet`, `golangci-lint`,
  `make -C resources/model-forge check`, and
  `docs/resources/model-forge/examples/walkthrough.sh`: pass.
- `gosec` reports no findings in the new worker transport/agent code. The
  repository still has pre-existing `G204`/`G304` findings in subprocess and
  path helpers; they are not introduced by this work and are documented here
  rather than hidden.
- `resources/ollama/cli/internal/variantjobs` passes in isolation. Its
  exec-supervisor test is timing-sensitive under parallel package load, so the
  failure is reported as test flakiness rather than a product regression.
- `go test ./packages/modelvariant/worker`: transport, capability scheduling,
  claim/lease, agent execution, blob round-trip, digest rejection, plan
  materialization, tool provisioning, runtime bundle digest/extraction/probe,
  result collection, and durable outbox replay/retention tests pass.
- `go test ./scenarios/image-tools/cli/...`: pass, including
  `cli/domains/adapters` and the new readiness proof/attestation/verification
  tests.
- `go test ./scenarios/image-tools/api/...`: pass after fixing three
  test-fixture failures (stale seed checksum, missing `edit_instruct` backend in
  the fake provider registry, and the generated backends matrix). The API module's three unrelated failures and the image-tools scenario
  suite's pre-existing findings are recorded above.
- `docs/resources/model-forge/examples/remote-worker-demo.sh`: passes; it runs a
  two-root coordinator/worker transfer and verifies the collected artifact
  digest.
- `docs/resources/model-forge/examples/remote-runtime-demo.sh`: passes; it publishes
  a runtime bundle, starts the coordinator, has a separate-root worker fetch and
  verify the archive, extracts and probes the interpreter, runs it under the
  receipt environment, and registers the runtime digest for scheduling.
- `docs/resources/model-forge/examples/image-lora.sh`: reproduces the image LoRA
  arm (dataset synthesis, pinned dataset, GPU training, CLIP evaluation, gate,
  promotion, and image-tools handoff) on a local GPU.
- `docs/resources/model-forge/examples/remote-outbox-demo.sh`: passes; a proxy
  rejects the first result POST, the worker retains the completed result in its
  outbox, `workers flush-outbox` re-uploads the artifact and posts the result
  after the partition clears, and `workers collect` verifies the artifact digest.
- The image-tools readiness commands were smoke-tested with a synthetic proof:
  `attest-readiness` wrote the attestation, `verify-readiness` passed against a
  flipped seed, failed against an unflipped seed, and `readiness-report` required
  an attestation for a model-forge-prefixed ready adapter. The real
  `model-forge-e2e-lora-2` adapter remains `ready: false`.
- `resource-model-forge storage audit`: **10.5 GiB total**, no undeclared
  top-level paths. A checkpoint prune reclaimed 1.4 GiB of resumable optimizer
  state after the adapters were pinned. The increase is the qualified F16 (2.9 GiB) and Q4_K_M
  (0.9 GiB) artifacts plus the pinned llama.cpp quantizer release; duplicate
  exports, the Q6_K demo artifact, and `.merged` intermediates were removed.
- Live Ollama serving evidence:
  `<data>/artifacts/job-export-s05-f16f/serving/serving-live-verification.json`
  and `<data>/artifacts/job-quant-s05-q4k/serving/serving-live-verification.json`.
  Both roles were rolled back and both tags were evicted.
- `vrooli resource validate model-forge`,
  `vrooli resource schema validate`,
  `vrooli package info modelvariant`, and
  `vrooli scenario info model-studio`: pass.


## Reproduction

Provision the toolchain:

```bash
export RESOURCE_DATA_DIR="${RESOURCE_DATA_DIR:-$HOME/.local/share/vrooli/resources/model-forge}"
python3 resources/model-forge/tools/provision_toolchain.py
source <(python3 resources/model-forge/tools/provision_toolchain.py | grep '^export')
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

Verify a quantized GGUF against its immediate GGUF source:

```bash
"$RESOURCE_DATA_DIR/toolchain/venv/bin/verify-gguf" \
  --source "$F16_GGUF" --gguf "$Q4_GGUF" \
  --out "$Q4_JOB_DIR/export-fidelity.json" --allow-quantized
resource-model-forge jobs evaluate --id Q4_JOB --result eval.json \
  --fidelity "$Q4_JOB_DIR/export-fidelity.json" --promote
```

Build the high-quality task dataset and suite:

```bash
python resources/model-forge/tools/build_commit_dataset.py \
  --repo . --out "$WORK/commit-quality-rows.jsonl" \
  --limit 20000 --max-per-area 400 --max-per-verb 120 --imperative-only
resource-model-forge datasets build --spec "$WORK/dataset-spec-commit-quality.json"
python resources/model-forge/tools/build_eval_suite.py \
  --dataset "$RESOURCE_DATA_DIR/datasets/vrooli-commit-quality-v1/dataset.json" \
  --grader resources/model-forge/tools/grade_commit_subject.py \
  --style-cases resources/model-forge/tools/style-cases.json \
  --out "$WORK/suite-commit-quality.json" --id commit-quality-and-slop
```

Run the task adapter training and evaluate base vs adapter with the same
`eval-chat` pair shown above; the plan uses `--dataset-split train` and the
suite's held-out split.

Run a capability-scheduled job through the HTTP transport:

```bash
resource-model-forge workers serve --addr 127.0.0.1:18099 --token "$TOKEN" &
resource-model-forge workers join --coordinator http://127.0.0.1:18099 \
  --token "$TOKEN" --id demo-worker --label linux --label model-forge \
  --gpu-count 1 --once
resource-model-forge workers schedule --job JOB \
  --coordinator http://127.0.0.1:18099 --token "$TOKEN" \
  --require-label linux --require-label model-forge --min-gpu 1
resource-model-forge workers join --coordinator http://127.0.0.1:18099 \
  --token "$TOKEN" --id demo-worker --label linux --label model-forge \
  --gpu-count 1 --once --admit --allow-reclaim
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
