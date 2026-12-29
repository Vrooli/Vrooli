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
| `ai-detection` | Local AI-text detection | The on-host detector runs and reads `human`. It abstains (`skipped`) on text below the detector's minimum length or when the binary is unavailable, and a confident `ai` band fails. |
| `employment-gap` | Employment-gap check | No gap of six months or more between recognized experience date ranges. A gap warns for context; time away is legitimate and needs no explanation. |
| `ats-parse` | ATS / HR-style parse | A résumé yields a name, an email, recognized sections, and no parse warnings; a cover letter has a greeting, at least 60 words, and no unresolved placeholders. |
| `used-facts` | Used-fact source verification | Every claim-like sentence (a claim verb or a strong figure) is supported by at least one linked fact. |
| `one-company` | One-company materials | The material names no saved employer other than its target. A cover letter that omits its target company warns. |
| `stale-posting` | Stale-posting filter | The posting's capture or posted date is within 7 days. |

`Blocking` marks a criterion whose failure fails the whole material. `employment-gap`
never blocks; it is a prompt to look. The report's `verdict` is `fail` if any
blocking check failed, `review` if only warnings remain, and `pass` otherwise.

## The detector is free and local

`ai-detection` uses [`packages/prosedetect`](../../../../packages/prosedetect), an
offline, deterministic detector with no service dependency and no API key. It
runs on this host, so no document text leaves the machine and nothing is spent.

The shipped reading is a documented **prior** (calibration `prosedetect-prior`,
`reliability: "prior"`), not a fitted model. It separates strongly formulaic text
(flagged `ai`) but does not reliably separate a moderately formulaic human/AI
pair. Fit a calibration before treating the score as decisive:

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
```

Unit tests, including one per criterion:

```sh
cd api && go test ./internal/jobs/ -run Acceptance -v
```
