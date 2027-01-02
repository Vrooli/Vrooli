# prosedetect

Local, deterministic detection of machine-generated prose.

`prosedetect` turns a passage into a **calibrated AI-likelihood** using a fixed,
versioned feature vector and a **calibration document**. It is offline, has no
service dependency, no third-party imports, and lives in the repository's root
Go module so importing it never forces a new module replace on a consumer.

```go
import "github.com/vrooli/vrooli/packages/prosedetect"

cal := prosedetect.MustDefaultCalibration()
reading := prosedetect.Score(cal, draft)
// reading.AILikelihood, reading.Band, reading.Flagged, reading.Contributions
```

```sh
# score a file with the shipped prior
prosedetect score --file draft.txt

# score with a fitted calibration
prosedetect score --calibration calibration.json --file draft.txt

# extract the versioned feature vector (used by the fitter)
prosedetect features --file draft.txt
prosedetect features --jsonl   # {"id","text"} per line -> {"id","vector"} per line
```

Two calibrations ship in `calibrations/`:

| File | `reliability` | What it is |
|---|---|---|
| `prior.json` | `prior` | A documented stylometric starting point, not a measured detector. It is the binary's default and separates only strongly formulaic text. |
| `fitted-repocorpus.json` | `fitted` | Fit on a labeled human/machine corpus. A consumer that ships this file in `calibrations/` beside the binary can select it automatically, and an `ai` band then fails acceptance rather than warning. |

`scenarios/prose-studio` does exactly that: its on-host detector adapter uses a
fitted calibration found beside the resolved binary unless
`PROSEDETECT_CALIBRATION` names another one.

## What it is, and what it is not

It is a **detector you own and can measure**. It returns a probability, a band,
and the per-feature contributions that moved the score, so a number can be
explained and a calibration can be replaced without touching code.

It is **not** a claim of authorship, and it is not a reason to remove a
machine-generation disclosure. AI-assisted writing is legitimate; the value here
is a local, reproducible signal that lets a studio see whether its output reads
machine-like and whether an anti-slop/style fine-tune actually moved it. The
shipped calibration is a documented **prior** (`reliability: "prior"`), not a
trained model — fit it on a labeled corpus before trusting a number.

## The two owned pieces

**Features** (`features.go`, `FeatureVersion`) are frozen and versioned. The
detector counts, per text:

| Feature | Reads |
|---|---|
| `mean_sentence_len`, `sentence_len_cv` | cadence; human prose varies sentence length more |
| `compression_ratio`, `type_token_ratio`, `mattr50`, `distinct2`, `self_repetition` | information density and reuse |
| `slop_rate`, `hedge_rate`, `contraction_rate`, `list_marker_rate` | formulaic filler, hedging, contractions, list scaffolding |
| `long_word_rate`, `function_word_rate`, `repeated_opener_rate` | lexical habits, function-word glue, repeated sentence openers |

`features_golden_test.json` pins the exact vector for fixed inputs. A change here
that moves a feature fails the pin and invalidates every fitted calibration — on
purpose.

**Calibrations** (`calibration.go`) are data: per-feature `mean`/`scale`/`weight`,
an `intercept`, band thresholds (`human_max`, `ai_min`, `flag`), a `target_fpr`
provenance, and a `revision`. A better detector is a new file with a new
revision. `DefaultCalibration()` returns the embedded prior.

## Rules the package holds

- **Short text fails closed.** Below `min_words` the result is
  `insufficient_evidence`, band `unknown`, `confident=false` — never a silent
  "human". Abstention is honest; guessing is not.
- **A calibration pins a feature version.** Mismatched versions are rejected.
- **Contributions reconstruct the logit,** so a score can be audited.
- **Deterministic.** Same bytes, same reading.

## Fitting a real calibration

`resources/model-forge/tools/fit_detector.py` reads labeled human/AI rows,
extracts features through this binary, fits a regularized logistic model on a
group-disjoint train split, sets the flag threshold at a target false-positive
rate on a calibration split, and reports AUROC/recall/FPR on a held-out test
split. See the model-forge [detection guide](../../resources/model-forge/docs/DETECTION.md).

```sh
go build -o packages/prosedetect/prosedetect ./packages/prosedetect/cmd/prosedetect
python3 resources/model-forge/tools/fit_detector.py \
  --rows corpus.jsonl --prosedetect ./packages/prosedetect/prosedetect \
  --out calibration.json --receipt receipt.json --target-fpr 0.01
```

## Consuming it

- `packages/modelvariant/evalrun` has a first-class `detector` grader and a
  `mean_ai_likelihood` suite metric, so a held-out suite can gate a fine-tune on
  whether its output reads less machine-like.
- `scenarios/prose-studio` uses it as a measurement sensor in its improve loop.

## Tests

```sh
go test ./packages/prosedetect/ -count=1
```
