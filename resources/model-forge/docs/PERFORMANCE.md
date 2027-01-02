# Training performance

The first 3B QLoRA bake-off was compute-heavy: 2 epochs, `max_seq_len 1536`,
batch 1, gradient accumulation 8, and two full model copies during evaluation.
The optimized run keeps the same base and task but changes the data shape, the
loss, and the batch:

| Knob | First run | Optimized run |
|---|---|---|
| Prompt | verbose rubric, prefix excerpt | compact rubric, risk-aware excerpt, 20-file cap |
| Sequence length | 1536 | 1024 |
| Micro-batch | 1 | 2 |
| Gradient accumulation | 8 | 4 |
| Epochs | 2 | 1 |
| Loss | all tokens | assistant completion only |
| Throughput | 1.476 rows/s | **2.314 rows/s** |
| Train time | ~55 min | **19.5 min** (`1169 s`) |
| Peak VRAM | 8.46 GiB | 9.08 GiB |
| Balanced accuracy | 0.610 | **0.8667** |

The optimized run is **~57% faster per row** and finishes in **~35% of the
wall-clock time** (one epoch instead of two), while improving accuracy by 25.7
points. It cleared the 0.80 floor and was promoted to
`review.local.commit-file-risk`.

## Benchmark frontier

Measured on the RTX 4070 Ti SUPER with idle services stopped, 254–270 rows,
20 optimizer steps, `sdpa`, gradient checkpointing unless noted:

| Config | Seq | Batch | Grad-acc | Rows/s | VRAM |
|---|---|---|---|---|---|
| baseline | 1536 | 1 | 8 | 1.47 | 7.85 GiB |
| shorter seq | 1024 | 1 | 8 | 1.83 | 6.54 GiB |
| shorter seq + batch 2 | 1024 | 2 | 4 | 1.69 | 9.07 GiB |
| seq 768 + batch 4 | 768 | 4 | 4 | 2.26 | 11.48 GiB |
| seq 512 + batch 4 | 512 | 4 | 4 | **3.44** | 8.90 GiB |
| compact prompts | 896 | 1 | 8 | 1.89 | 6.23 GiB |
| compact prompts | 896 | 2 | 4 | 2.18 | 8.34 GiB |
| compact + completion loss | 896 | 2 | 4 | 2.21 | 8.34 GiB |
| **compact + completion loss** | **1024** | **2** | **4** | **2.29** | **8.03 GiB** |
| batch 4 at seq 1024 | 1024 | 4 | 4 | 1.62 | 12.52 GiB |
| `torch_compile` (20 steps) | 1024 | 1 | 8 | 1.35 | 6.19 GiB |

Observations:

- **Sequence length dominates.** 1536 → 1024 is +24%; 768 is +54%; 512 is
  +133%. But a shorter sequence truncates the assistant response, which is worse
  than useless. The compact rubric and a 900-character risk-aware excerpt bring
  the p50 prompt to ~678 tokens and the max under 1024, so seq 1024 is safe.
- **Batch 2 is the sweet spot at seq 1024.** Batch 4 OOMs or regresses because
  the activation and logits memory dominates.
- **`torch.compile` does not pay off for a 20-step run.** Compilation and
  recompilation exceed the savings; only consider it for much longer runs.
- **Completion-only loss** focuses the gradient on the answer. It enables one
  epoch instead of two without losing accuracy.
- **One process for evaluation.** Loading two 3B models (base and adapter) at
  once needs ~12.4 GiB. `eval_adapter_inproc.py` loads the base once, generates
  base outputs, attaches the adapter in place, and generates the candidate. It
  halves evaluation memory and removes two HTTP servers.

## Recommended command shape

```bash
python resources/model-forge/tools/build_commit_triage.py \
  --repo . --out rows.jsonl \
  --limit 3000 --max-files-per-commit 3 \
  --compact-rubric --diff-chars 900 --max-prompt-files 20 \
  --max-per-kind 4000 --max-per-risk 1200

# plan overrides
{
  "rank": 32, "alpha": 32, "dropout": 0.05,
  "epochs": 1, "learning_rate": 0.0001,
  "batch_size": 2, "gradient_accumulation": 4, "max_seq_len": 1024,
  "quantization_bits": 4,
  "target_modules": ["q_proj","k_proj","v_proj","o_proj","gate_proj","up_proj","down_proj"],
  "performance": {
    "gradient_checkpointing": true,
    "attn_implementation": "sdpa",
    "tf32": true,
    "completion_only": true
  }
}
```

Evaluate with:

```bash
python resources/model-forge/tools/eval_adapter_inproc.py \
  --base "$BASE" --adapter "$OUT/adapter" --suite suite.json \
  --out "$OUT/eval.json" --job "$JOB" \
  --base-digest "$BASE_DIGEST" --candidate-digest "$CAND_DIGEST" \
  --case-manifest-sha "$CASE_DIGEST" --max-tokens 32
```

## What is still on the table

- **Unsloth or a fused QLoRA kernel** would be the next step beyond the ~57%
  gain; it is a pinned dependency decision, not a plan flag.
- **Packing** short examples could recover the remaining padding waste.
- **Pre-tokenized dataset cache** would remove the startup tokenization pass.
- **Longer runs** should re-test `torch.compile`; the 20-step measurement is
  dominated by compile time.
