# Local writing models and the human-voice lane

Prose Studio routes every write through AI Gateway roles. It never names a
model or holds a provider credential. This guide explains the local writing
lane that keeps the default `write.human` route useful when the hosted Prose
provider is waitlisted or unavailable.

## How `write.human` resolves

`config/inference-role-catalog.json` orders `write.human` as:

1. `prose` — the hosted specialist, when provisioned and available
2. `ollama` via `write.default` — the main local writer (Gemma 4 12B)
3. `ollama` via `write.human.local` — the specialized local human-voice writer
   kept as an explicit fallback while it matures
4. hosted general prose fallbacks (`openrouter`, `orcarouter`, `lpbs`)

Prose Studio's `prose-studio/human-voice` profile declares `locality: local_first`.
AI Gateway ranks local candidates ahead of remote ones for that profile, so an
installed, rights-eligible local writer is selected automatically when the host
has capacity; if it is unavailable or fails, the ordered candidates fall back to
the next local writer or hosted routes. A profile that explicitly asks for
`remote_only` still refuses local providers.

Why `write.default` leads the local lane: the 2026-12-15 Prose review compared
six real briefs across Gemma 4 12B, AMKemma 3.3 Write and Cadence-9B. Gemma
4 12B was the only local model that consistently produced coherent, complete
answers, while AMKemma's Q4 output failed multi-part instruction following (for
example, splitting a two-part request across drafts, inventing meta-commentary
and producing fragments). AMKemma remains installed and selectable as a fallback
and experiment; it is not removed. See
`artifacts/prose-review-2026-12-15/REVIEW.md` for exact runs and evidence.

Inspect current roles and local bindings:

```bash
prose-studio write models --json
resource-ollama policy resolve --role write.human.local --json
resource-ollama policy audit --json
```

Every run records the actual `provider` and `model` in its steps and receipt.
Check those fields instead of assuming which route served the draft.

## Current local candidates

### Gemma 4 12B — primary local writer

- Model: `gemma4:12b` (Q4, 7.0 GB disk estimate; 12 GiB VRAM claim)
- License: Apache-2.0 (see `resources/ollama/model-policy.json`)
- Role: `write.default`, whose first candidate is `ollama/write.default`
- Gateway route: `write.human` -> `ollama/write.default` on local-first profiles,
  and `write.default` -> `ollama/write.default`
- 16k context; deterministic, structured output and multi-part brief handling
  were substantially stronger than the specialized small local writer in the
  review.
- Still not a frontier hosted writer: verify facts, format and wording on real
  briefs before publishing.

### AMKemma 3.3 Write — fallback / experimental local human-voice writer

- Model: `amkemma-write:3.3-q4` (Q4_K_M GGUF, 3.43 GB)
- Source: `https://huggingface.co/amkkk/AMKemma-3.3-Write`, revision
  `ed759ac40a16ac99a118bbcad0b46d5661278d46`
- Base: `google/gemma-4-E2B-it` at revision
  `3e22461f65e89153144f8adb70e3b8c2cc9845a7`
- License: Apache-2.0; retain the license and NOTICE when redistributing
- Role: `write.human.local` in `resources/ollama/model-policy.json`
- Gateway candidate: `write.human` -> `ollama/write.human.local` after the main
  local writer
- Recommended generation settings: thinking off; temperature ~0.8, top_p ~0.95,
  top_k 50 (the role declares temperature/top_p and exposes temperature)
- The model card's benchmark tables describe BF16 weights, not this Q4_K_M GGUF;
  validate local outputs against real briefs.

Import and bind a fresh host:

```bash
resource-ollama models import-gguf \
  --file /path/to/AMKemma-3.3-Write-Q4_K_M.gguf \
  --name amkemma-write:3.3-q4 \
  --sha256 b50abc7636ecd96e58303416f23064dc942bff5274aec4e9014e5bc63f794ffa \
  --license Apache-2.0 \
  --rights-source https://huggingface.co/amkkk/AMKemma-3.3-Write/blob/ed759ac40a16ac99a118bbcad0b46d5661278d46/LICENSE.txt

python3 resources/ollama/tools/bind_model_identity.py \
  --model amkemma-write:3.3-q4 \
  --license Apache-2.0 \
  --license-url https://huggingface.co/amkkk/AMKemma-3.3-Write/blob/ed759ac40a16ac99a118bbcad0b46d5661278d46/LICENSE.txt \
  --license-revision ed759ac40a16ac99a118bbcad0b46d5661278d46 \
  --classification unrestricted \
  --lineage upstream_model:amkkk/AMKemma-3.3-Write:ed759ac40a16ac99a118bbcad0b46d5661278d46 \
  --lineage upstream_model:google/gemma-4-E2B-it:3e22461f65e89153144f8adb70e3b8c2cc9845a7 \
  --obligation "retain the supplied Apache License 2.0 text and any supplied NOTICE when redistributing the artifact"
```

The model is in the Ollama capacity claim profile at 5.5 GiB VRAM. If the model
is not installed or capacity is refused, `write.human` skips the local candidate
and uses the next ordered fallback rather than failing the request.

### Cadence-9B — explicit noncommercial experiments only

- Model: `cadence:9b-nc`
- Source: `https://huggingface.co/abhisheke203/cadence-9b`
- License: CC BY-NC 4.0 (noncommercial only)
- Role: `write.cadence` (one local candidate, no hosted fallback)
- Select explicitly with `--model write.cadence --local-only`
- **Exclude paid, client, marketing and monetized projects.** Use only for
  personal noncommercial experiments and note the attribution. The operator's
  current model-rights context allows any license class for normal local
  inference, but monetized and hosted uses remain license-bound; this boundary is
  not permission to use Cadence output in commercial work.

### Panda-1 — evaluated, not yet admitted

- Source: `https://huggingface.co/aicodeking2/panda-1`
- Base: `Qwen/Qwen4-35B-A3B` (35B total / 3B active MoE) plus a LoRA adapter
- License: `mit-attribution-panda` (requires visible attribution to Panda-1,
  the Hugging Face repo, and bambooed.ai in any public product/demo/derivative),
  with the upstream Qwen license also applying
- Not yet an installed/quantified Docker/Ollama model; the 35B base plus adapter
  needs a merged or adapter-aware quantized serving path and capacity review
  beyond the current 16 GiB GPU/CPU budget. It is recorded as an evaluation
  candidate, not an automatic route.

### HumanizeEval — not a model

`https://www.humanizereval.com/` is a third-party leaderboard for detector
evasion tools (by StealthGPT), not a writing-model candidate. Prose Studio's
D-010 stands: "human-sounding" means prose quality with machine-generation
disclosure preserved, not detector evasion. Do not use detector scores as a
selection or ranking target.

## Measured review and feedback

Use the Prose Studio review board to compare local writers on real briefs with
exact run IDs, provider/model, claims and constraints, then export the operator
feedback JSON into the next situation/profile update. The review board is an
operator aid; it never approves, publishes or trains a model automatically.

Collect and evaluate evidence reproducibly:

```bash
python3 scenarios/prose-studio/scripts/prose_review.py collect \
  --spec artifacts/prose-review-2026-12-15/review-spec.json \
  --out artifacts/prose-review-2026-12-15/runs.json
python3 scenarios/prose-studio/scripts/prose_review.py evaluate \
  --spec artifacts/prose-review-2026-12-15/review-spec.json \
  --runs artifacts/prose-review-2026-12-15/runs.json \
  --out artifacts/prose-review-2026-12-15/review.json \
  --markdown artifacts/prose-review-2026-12-15/REVIEW.md
```

The collector batches by model so the local model stays warm, verifies that each
step served the expected model, and retries invalid or fallback runs. The
evaluator runs brief-specific deterministic checks (length, required parts,
disclosures, forbidden claims, timing, meta-commentary) and keeps the operator's
ratings/notes separate from those checks.

Export validation and summary of operator feedback:

```bash
python3 scenarios/prose-studio/scripts/review_feedback.py validate feedback.json
python3 scenarios/prose-studio/scripts/review_feedback.py summary feedback.json --json
python3 scenarios/prose-studio/scripts/review_feedback.py record feedback.json --out docs/feedback/2026-12-15.json
```

The current review board, automated review report and raw runs live under
`artifacts/prose-review-2026-12-15/` (baseline failures are preserved in
`baseline-runs.json`). Prose Studio now generates each requested alternative as
its own complete single-draft call and reviews each draft independently; that
removes the truncation, part-splitting and empty-second-field failures caused by
asking small local models to emit two complete drafts in one response. The
baseline comparison on the board shows what changed; the editorial assessment
states what still blocks production use.
