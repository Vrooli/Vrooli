# Job-material acceptance

Every résumé or cover letter the job-readiness workflow prepares is checked
against the same acceptance criteria before a person sends it. The checks are
named, deterministic, and each one reports `pass`, `warn`, `fail`, or `skipped`
with the evidence that produced it. Nothing here sends or submits an
application, and the only check that runs an external process runs it locally.

The single surface is `POST /api/v1/jobs/acceptance` (implementation:
[`api/internal/jobs/acceptance.go`](../../api/internal/jobs/acceptance.go)).
The same checks are callable in-process through `jobs.Evaluate`.

## The criteria

| id | Criterion | Passes when |
| --- | --- | --- |
| `ai-detection` | Local AI-text detection | With a **fitted** calibration (`detector.calibrated: true`), a `human` band passes, `mixed` warns, and a confident `ai` band fails. With the uncalibrated shipped prior, the reading is always an advisory `warn` (non-blocking) and never passes or blocks the material. It abstains (`skipped`) on text below the minimum length or when the binary is unavailable. |
| `employment-gap` | Employment-gap check | No gap of six months or more between recognized experience date ranges. A gap warns for context; time away is legitimate and needs no explanation. |
| `ats-parse` | ATS / HR-style parse | A résumé yields a name, an email, recognized sections, and no parse warnings; a cover letter has a greeting, at least 60 words, and no unresolved placeholders. |
| `used-facts` | Used-fact source verification | Every claim-like sentence (a claim verb or a strong figure) is supported by at least one linked fact. A compound sentence may cite one fact per claim-like clause (for example "I cut latency …, and I mentored …") when each clause matches its own fact. |
| `one-company` | One-company materials | The material names no saved employer other than its target. A cover letter that omits its target company warns. |
| `stale-posting` | Stale-posting filter | The posting's capture or posted date is within 7 days. |

`Blocking` marks a criterion whose failure fails the whole material. `employment-gap`
never blocks; it is a prompt to look. The report's `verdict` is `fail` if any
blocking check failed, `review` if only warnings remain, and `pass` otherwise.

## The detector calibration

`ai-detection` is only decisive when a **fitted** calibration is in place. Prose
Studio scores with the fitted calibration shipped beside the detector binary
(`packages/prosedetect/calibrations/fitted-repocorpus.json`), which the on-host
detector adapter selects automatically; `PROSEDETECT_CALIBRATION` overrides it.
The shipped prior is the fallback when no fitted calibration is found, and an
uncalibrated reading never passes or blocks a material.

The calibration is data, not code: a better one is a new file with a new
revision. It records its own corpus, its threshold rule, and the measured
operating point (AUROC, recall, false-positive rate) in `provenance` and `notes`.
Refit it with `resources/model-forge/tools/fit_detector.py` when the corpus or
the generators change; see the model-forge
[detection guide](../../../../resources/model-forge/docs/DETECTION.md).

**Read the result as a style signal, not a verdict on authorship.** A `mixed` or
`ai` reading on a cover letter is a prompt to revise toward the writer's own
voice, not proof a person did not write it. The cover-letter genre sits high in
this feature space, so a letter reading is a weaker signal than a résumé reading;
the calibration records that limit.

## Source tracking

Use **Evidence bank** to enter the exact result and its source together.
For example, record the metric, period and denominator in the fact, then
name the report and page in **Source (optional)**. The picker shows that
source when attaching the fact to a résumé or letter. The paired review
shows it with each matched claim. The source is a reference for human
verification. Prose Studio does not fetch the report or verify its contents.

A saved fact may carry a `source` string recording where the verified claim came
from (a prior résumé line, performance review, portfolio link, and so on). The
acceptance report carries that provenance forward:

- `used-facts` evidence lists each supported sentence with the linked fact IDs
  and their sources (`supported: "…" ← f1 (source: …)`), and each unsupported
  sentence separately.
- `claimSources` is a machine-readable list of every checked claim sentence with
  its `factIds`, `sources`, and `supported` flag.
- Each material keeps its own linked `factIds`; a claim supported in the résumé
  does not silently support the same claim in the cover letter.
- `detector.calibrationId` and `detector.reliability` record which detector
  calibration produced the AI-text reading.

## Validating a paired packet

When saving a posting, enter the employer’s publication date if available.
Opening creation and updates accept an optional `posted_on` date in
`YYYY-MM-DD` format. The review uses an explicit RFC3339 `postedAt`
override first, then the saved publication date, then the capture date.
The last case only establishes when the job was saved. Future dates
trigger a warning. Verify the opening directly before applying.

In **Job readiness**, open **Cover letters** and find the saved letter.
Select a résumé for the same opening or your saved baseline, then choose
**Check both documents**. Each document has its own findings. Review
unsupported claims against the facts linked to that document. Changing
the selected résumé clears the previous result. Run the check again after
changing a draft or its evidence. This action sends nothing to an employer.

`POST /api/v1/jobs/packet/acceptance` validates a saved résumé and cover letter
that belong to the same opening:

```json
{ "openingId": "<opening-id>",
  "resumeId": "<resume-id>",
  "coverLetterId": "<cover-letter-id>",
  "postedAt": "2026-12-28T09:00:00Z",
  "now": "2026-12-29T12:00:00Z" }
```

It returns each material's full `AcceptanceReport` (`resume`, `coverLetter`)
plus a combined `verdict`: `fail` if either material fails, `review` if either
needs review, and `pass` only when both pass. A résumé and letter that reference
different openings are rejected with `400` rather than silently reviewed
against the wrong target. `openingId` may be omitted when both materials already
carry the same opening ID.

The repository ships four original, synthetic paired samples with fictional
people, companies, and `example.com` addresses under
`api/internal/jobs/testdata/samples/`: three realistic passing packets
(logistics coordinator, operations analyst, software engineer) and one flawed
packet (unsupported figure, stale posting, missing target company) that must
fail. They are used by the acceptance tests and contain no personal data.

## The detector is free and local

`ai-detection` uses [`packages/prosedetect`](../../../../packages/prosedetect), an
offline, deterministic detector with no service dependency and no API key. It
runs on this host, so no document text leaves the machine and nothing is spent.

The shipped reading is a documented **prior** (calibration `prosedetect-prior`,
`reliability: "prior"`, `calibrated: false`), not a fitted model. It separates
strongly formulaic text (flagged `ai`) but does not reliably separate a
moderately formulaic human/AI pair. Because it is uncalibrated, `ai-detection`
reports `warn` with `blocking: false` and an explicit limitation for every
reading from the prior: it never passes a material and never blocks one. Fit a
calibration before treating the score as decisive:

```sh
go build -o packages/prosedetect/prosedetect ./packages/prosedetect/cmd/prosedetect
python3 resources/model-forge/tools/fit_detector.py \
  --rows corpus.jsonl --prosedetect ./packages/prosedetect/prosedetect \
  --out calibration.json --receipt receipt.json --target-fpr 0.01
```

Set `PROSEDETECT_CALIBRATION` to the fitted file, or `PROSEDETECT_BIN` to the
binary, for the API process. Only if a fitted local detector still proves
inadequate should a hosted detector be considered; the external providers
(`pangram`, `gptzero`) live behind the inspection domain's explicit
`--consent-external` gate and are never called by this acceptance path.

The detector is a signal, not a verdict. Machine-generation disclosure is
preserved on every candidate (decision D-010); the criterion never frames a
verb or target in terms of evading it.

## Running it

```sh
# saved material by id
curl -sS -X POST "http://localhost:${API_PORT}/api/v1/jobs/acceptance" \
  -H 'Content-Type: application/json' \
  -d '{"kind":"resume","id":"<resume-id>","now":"2026-12-29T12:00:00Z"}'

# unsaved material, inline, with the target company and linked facts
curl -sS -X POST "http://localhost:${API_PORT}/api/v1/jobs/acceptance" \
  -H 'Content-Type: application/json' \
  -d '{"kind":"cover-letter","company":"Acme","openingId":"<opening-id>",
       "content":"Dear Acme team, …","factIds":["<fact-id>"]}'

# paired saved resume + cover letter for one opening
curl -sS -X POST "http://localhost:${API_PORT}/api/v1/jobs/packet/acceptance" \
  -H 'Content-Type: application/json' \
  -d '{"resumeId":"<resume-id>","coverLetterId":"<cover-letter-id>",
       "postedAt":"2026-12-28T09:00:00Z","now":"2026-12-29T12:00:00Z"}'
```

Unit tests, including one per criterion, the paired realistic samples, source
tracking, and the uncalibrated-detector behaviour:

```sh
cd api && go test ./internal/jobs/ ./handlers/jobs/ -run 'Acceptance|Packet|UsedFacts|Uncalibrated' -v
```
