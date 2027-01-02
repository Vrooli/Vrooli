# Local AI-text detection as a slop signal

Prose Studio carries machine-generation disclosure on every candidate (decision
D-010) and does **not** treat a detector score as a target. What it does use is
the *methodology* of AI-text detection as a measurable property of machine prose:
formulaic filler, uniform cadence, repeated openers, hedging. This guide covers
the local detector, how the improve loop reads it as a slop signal, and how a
fitted calibration is produced. Detector-evasion-as-a-goal stays out of scope
(D-010); finding and reducing slop is in scope.

## The detector

`packages/prosedetect` is a local, deterministic detector. It returns an
AI-likelihood in `[0,1]`, a band (`human`/`mixed`/`ai`/`unknown`), and the
per-feature contributions that moved the score. It is offline and has no
service dependency.

```sh
go build -o packages/prosedetect/prosedetect ./packages/prosedetect/cmd/prosedetect
./prosedetect score --file draft.txt          # the shipped prior
./prosedetect score --calibration cal.json --file draft.txt   # a fitted calibration
```

Short text (`< min_words`) returns `band: unknown`, `confident: false`. That is an
abstention, not a verdict; never treat it as "human".

## In the improve loop

The assessment engine has a `detect` built-in check, declared as the sensor
`critic:check-detect` owned by `prose-studio`. It flips the detector's
AI-likelihood into a `0..10` **humanlike** score (10 = reads human, 0 = reads
fully machine-like) and abstains on text too short to certify.

```sh
# put the binary on PATH, or set PROSEDETECT_BIN; set PROSEDETECT_CALIBRATION for a fitted model
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> run
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> assess
```

A low `check-detect` score is a slop signal: the draft reads formulaic. It is one
signal among several (`substance`, `tokens`, the deterministic text metrics in
`packages/textmetrics`, the operator's own rating). It steers the next revision;
it does not, on its own, decide that a draft is good.

## In the review board (live)

The same detector is registered inside the scenario's `inspection` domain as the
reader-facing `prosedetect` check, so `write review` reports humanlikeness
locally. It is deliberately **consent-free**: it runs a local binary, so no
document text leaves the host, unlike `pangram`/`gptzero` which stay behind
`--consent-external`.

```sh
printf '%s' "In today's fast-paced world, it is important to note…" \
  | prose-studio write review - --json
# detectors: local-signals, prosedetect, pangram (skipped), gptzero (skipped)
```

It locates the binary via `PROSEDETECT_BIN`, then `PATH`, then the repository
build (`go build -o packages/prosedetect/prosedetect ./packages/prosedetect/cmd/prosedetect`).
Set `PROSEDETECT_CALIBRATION` to a fitted calibration; without it the shipped
prior is used. On text too short to score it reports "Too short to score"
rather than a number.

Measured on the last review board (33 drafts, fitted calibration): local writers
rank `write.default` 0.54 → `write.human` 0.42 → `write.cadence` 0.23 (lower is
more human), and formats rank video-script 0.16 … book-sale-page 0.61.

## Fitting a calibration

The shipped calibration is a documented prior (`reliability: "prior"`). To make a
number reliable, fit it on a labeled human/AI corpus:

```sh
python3 resources/model-forge/tools/fit_detector.py \
  --rows corpus.jsonl --prosedetect ./packages/prosedetect/prosedetect \
  --out calibration.json --receipt receipt.json --target-fpr 0.01
```

The fitter assigns rows to group-disjoint splits, fits a regularized logistic
model, sets the detection threshold at a target **human false-positive rate**, and
reports AUROC/recall/FPR on a held-out split. Human text for the corpus must be
rights-clear and consented; the operator voice corpus lives under
`~/private/presence` behind `presence_corpus_gate.py` and stays out of the
repository. See the model-forge [detection guide](../../../../resources/model-forge/docs/DETECTION.md).

## Anti-slop and style fine-tunes

The same signal closes the training loop in `resources/model-forge`:

- SFT data for a low-filler style: `build_noslop_dataset.py` (operator-authored,
  distinct from the eval prompts), or `datasets ingest` for a target-style corpus
  with the `lora-sft` recipe.
- Training: `peft_train.py` through a `lora_sft`/`qlora_sft` job.
- Evaluation: a held-out suite with `detector` cases. The suite records
  `mean_ai_likelihood` (lower is better) for each arm, so a fine-tune is judged on
  whether it reads less machine-like — **with `pass_rate` and `refusal_rate`
  guardrails**, so quality is not traded for terseness.

## External benchmarks

For a public, source-grouped benchmark such as RAID, stage the pinned labels and
a score CSV and run `scripts/raid_detector_eval.py` (see
[raid-detector-evaluation.md](raid-detector-evaluation.md)). The fitter is the
local path; the RAID evaluator is the external path; both consume the same
detector score.

## Boundary (D-010)

The detector is a **quality measurement**, not an evasion target. Do not frame
any verb, target, or interface copy in terms of "passing the detector", and keep
the machine-generation disclosure on every candidate. If a future need is to
optimize a detector score directly, that reopens D-010 and is an operator
decision, not a quiet change here.
