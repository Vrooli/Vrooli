# Local AI-text detection and anti-slop training

This document covers the closed loop between three existing pieces:

1. a **local detector** — [`packages/prosedetect`](../../packages/prosedetect),
2. a **calibration fitter** — [`tools/fit_detector.py`](../tools/fit_detector.py),
3. a **held-out evaluation gate** — the `detector` grader and
   `mean_ai_likelihood` metric in
   [`packages/modelvariant/evalrun`](../../packages/modelvariant/evalrun).

The goal is to make "does this model read human / not-slop?" a **measured,
reproducible, local** signal, and to let the promotion gate reward a fine-tune
that improves it.

## Why

AI-generated prose is fluent but often formulaic: uniform sentence length,
repeated openers, hedging, filler. Detectors such as Pangram and the open
[Anagram](https://anagram.cal-data-audit.org/) family show the signal is real and
that **false-positive rate on human text is the metric that matters**. The
Anagram data pipeline also shows the hard part: labeled data must cover many
generation tasks and be refreshed as generators change, and a static benchmark
saturates.

So this work does not ship a frozen "AI or not" oracle. It ships:

- a deterministic detector whose decision is **data** (a calibration), so it can
  be retrained without an engine change;
- a **fitter** so a team turns a labeled corpus into a calibration at a chosen
  false-positive rate;
- an **eval metric** so a fine-tune is judged on the same signal the detector
  produces.

## The detector grader and `mean_ai_likelihood`

An eval suite may set a case grader `{"kind": "detector"}`. It fails when the
model output reads AI-like to `prosedetect`, and **fails closed** when the output
is too short to certify:

```json
{
  "id": "prose-paragraph",
  "input": "Write a short update for a customer.",
  "grader": {"kind": "detector"}
}
```

Every run also records, per arm:

- `mean_ai_likelihood` — the mean detector probability over cases long enough to
  score (**lower is better**);
- `detector_scored_cases` — how many cases were long enough to score.

`mean_ai_likelihood` is a lower-is-better metric the gate already understands
(the same shape as `slop_rate`). A recipe can therefore declare it as the
primary metric for a de-slop or human-voice fine-tune:

```json
"evaluation": {"required": true, "primary_metric": "mean_ai_likelihood", "min_delta": 0.05}
```

A suite may also name a fitted calibration so the gate uses it instead of the
shipped prior:

```json
{"detector_calibration": "/abs/path/calibration.json"}
```

The built-in noslop suite already produces this metric alongside `slop_rate`, so
an existing `abliterate-noslop` or `lora-sft` run can be re-gated on it without a
new suite.

## Building a labeled corpus

Rows are JSONL with `text`, `label` (`human`/`ai`), and a `group` that bounds
leakage (a group never spans two splits):

```json
{"id": "01", "text": "...", "label": "ai", "group": "gpt6-blog-post-14"}
{"id": "02", "text": "...", "label": "human", "group": "operator-corpus-03"}
```

Source discipline:

- **Human text** must be rights-clear and consented. The operator voice corpus
  lives under `~/private/presence` behind the consent gate
  (`scenarios/prose-studio/scripts/presence_corpus_gate.py`) and must stay out
  of the repository.
- **AI text** is generated with the pinned generators you care about, across
  *tasks* (rewrite, continue, reply, summarize, humanize), not one open-ended
  prompt. `build_noslop_dataset.py` and `build_noslop_suite.py` show the task
  mix and the leakage guard (training prompts must not equal eval prompts).
- Record the generator and task in `group` so a per-generator breakdown is
  possible later.

`datasets ingest` can normalize these from real sources (git, agent-manager
transcripts, text folders, prompt-manager skills) with rights pins and scrub
facts; then export the built rows as the fitter's `--rows`.

## Fitting a calibration

```sh
go build -o packages/prosedetect/prosedetect ./packages/prosedetect/cmd/prosedetect

python3 resources/model-forge/tools/fit_detector.py \
  --rows corpus.jsonl \
  --prosedetect ./packages/prosedetect/prosedetect \
  --out calibration.json --receipt receipt.json \
  --target-fpr 0.01 --human-band-fpr 0.05
```

The fitter:

- assigns rows to train/calibration/test by **group hash** (no source leaks
  across splits) unless `--use-partition-field` is set;
- standardizes features on the train split, fits an L2-regularized logistic
  model deterministically;
- picks `thresholds.flag` as the smallest cutoff whose **false-positive rate on
  the calibration split** is at or below `--target-fpr` (default 1%);
- sets `human_max` at `--human-band-fpr` (default 5%) so the `mixed` band is
  bounded on both sides;
- reports AUROC, recall, FPR, precision and F1 on the held-out `test` split;
- writes a `reliability: "fitted"` calibration and a receipt.

A small corpus makes the calibration-split threshold unstable: a split can miss a
genre that scores high (cover letters, for example), so the blocking cutoff swings
run to run. For a gate that blocks an action, prefer the **reference-corpus rule**:

```sh
python3 resources/model-forge/tools/fit_detector.py \
  --rows corpus.jsonl --prosedetect ./packages/prosedetect/prosedetect \
  --out calibration.json --threshold-from-full-corpus --threshold-margin 0.05
```

`--threshold-from-full-corpus` sets `flag`/`ai_min` above the highest-scoring
human document in the **whole** corpus plus `--threshold-margin`, and sets
`human_max` at `--human-band-fpr` over the whole human class. The blocking band
is then a reference-corpus claim with a measured zero false-positive rate on the
human reference set, traded for lower recall. `--note "..."` (repeatable) records
corpus and interpretation notes in the calibration itself.

Rerunning on the same rows produces byte-identical output.

## Evaluating on a public benchmark

For an external, source-grouped benchmark such as RAID, stage the pinned labels
and a score CSV (one row per sample, higher = more AI) and use
`scenarios/prose-studio/scripts/raid_detector_eval.py`. It reports
precision/recall/FPR/AUROC with source-group bootstrap intervals and refuses
incomplete provenance. The fitter is the *local* path; the RAID evaluator is the
*external* path. Both consume the same detector score.

## The anti-slop / style loop

| Step | Tool |
|---|---|
| Collect a labeled detector corpus (human repo prose + local-model rewrites/expansions) | `build_detector_corpus.py` |
| Fit a detector calibration on it | `fit_detector.py` |
| Build anti-slop SFT data | `build_noslop_dataset.py` (operator-authored, eval-disjoint) |
| Build de-slop (AI→human) SFT data | `build_humanize_dataset.py` (pairs each AI row with its human source) |
| Build style SFT data from a voice corpus | `build_style_dataset.py` (completion or text rows, document-grouped splits) |
| Build from real sources | `datasets ingest` (git, agent-manager transcripts, text folders, prompt-manager skills) |
| Train | `peft_train.py` via a `lora_sft`/`qlora_sft` job |
| Evaluate | a held-out suite with `detector` cases; gate on `mean_ai_likelihood` |
| Serve | the variant catalog + serving owner |

A candidate that lowers `mean_ai_likelihood` **and** keeps `pass_rate` and
`refusal_rate` inside guardrails is the evidence that slop was trained out,
rather than traded for terse or broken answers. Because the detector is local and
deterministic, this evidence is reproducible without a hosted judge.

## Measured: an anti-slop run that iterated to a real result

On this host (RTX 4070) with Qwen2.5-1.5B-Instruct, a 52-case prose suite graded
by the fitted detector:

1. **Corpus + detector.** `build_detector_corpus.py` produced 300 rows (60 human
   repo paragraphs, 240 local-model rewrites/expansions from 2 generators, 60
   documents). `fit_detector.py` fit a calibration at a 1% target human FPR:
   **AUROC 0.94** on held-out documents.
2. **Anti-slop only** (112 direct-answer rows): slop_rate 0.167 → 0.000, refusal
   0.019 → 0.000, pass_rate 0.865 → 0.962, but `mean_ai_likelihood` only
   0.561 → 0.526 — and outputs became verbose, repetitive enumerations
   (output_tokens 85 → 105). Slop out, overfitting in.
3. **Anti-slop + de-slop** (adds 180 AI→human pairs from the corpus, milder LR):
   slop_rate stays 0.000, pass_rate 0.962, and `mean_ai_likelihood`
   **0.561 → 0.332** (69% of scored cases read more human). This is the shipped
   recipe for "train slop out": pair direct answers with human-voice rewrites,
   and read the result on `mean_ai_likelihood`, not on slop phrases alone.

The direct-answer slice alone optimises the phrase rubric and misses the
detector; the human-voice slice moves the detector. That is why the loop is
measured, not asserted.

## Boundaries

- Human false-positive rate is the number to watch; a detector tuned only for
  recall is not useful.
- The detector measures *style*, not authorship or intent. Keep machine
  generation disclosure (prose-studio decision D-010): the point is better,
  more human prose, not passing a detector as an end in itself.
- A calibration is only as good as its corpus. Refresh the corpus as generators
  change and rerun the fitter; a stale calibration degrades exactly the way the
  Anagram article shows static detectors do.
