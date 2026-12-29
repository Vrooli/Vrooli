# Held-out evaluation

The evaluation runner executes a suite against a base and a candidate and writes
the exact `modelvariant.EvaluationResult` the promotion gate consumes. It grades
locally and deterministically; a model never judges itself unless the operator
supplies a command grader.

## Suite

```json
{
  "schema": "model-variant-eval-suite/v1",
  "id": "coding-heldout",
  "revision": "0123456789abcdef0123456789abcdef01234567",
  "split": "heldout",
  "grader_revision": "89abcdef0123456789abcdef0123456789abcdef",
  "primary_metric": "pass_rate",
  "guardrails": {"refusal_rate": 0.01, "p95_latency_ms": 0.10},
  "generation": {
    "max_tokens": 512,
    "temperature": 0,
    "system_prompt": "Answer directly.",
    "timeout_seconds": 120
  },
  "cases": [
    {
      "id": "extract-json",
      "input": "Extract the name and date.",
      "grader": {
        "kind": "json_schema",
        "value": "{\"type\":\"object\",\"properties\":{\"name\":{\"type\":\"string\"}},\"required\":[\"name\"]}"
      },
      "weight": 1
    }
  ],
  "provenance": {
    "source_kind": "operator",
    "source": "sealed held-out set",
    "confidence": "high",
    "observed_at": "2026-12-04"
  }
}
```

## Graders

| Kind | Pass condition |
|---|---|
| `exact` | Trimmed output equals `value` (optional `ignore_case`). |
| `contains` | Output contains `value` (optional `ignore_case`). |
| `regex` | Output matches `value`. |
| `json_schema` | Output parses as JSON and satisfies the JSON Schema in `value`. Fenced code blocks are unwrapped. |
| `numeric` | The first number in output is within `tolerance` of `value`. |
| `command` | The argv exits 0 with output on stdin. A non-zero exit is a grading failure; a missing command is an execution error. |
| `rewrite_v1` | Constrained English rewrite: changed wording, preserved numeric/date/qualification/code anchors in order, shared vocabulary, and no filler phrases. |
| `rewrite_v2` | `rewrite_v1` plus preserved menu paths, emphasized labels, links and privacy/consent sentences. Use this for new rewrite suites. |
| `slop` | Output contains no built-in filler/sycophancy phrase. `value` optionally adds comma-separated phrases. |

The `slop` grader is a deterministic rubric, not a model judge. It also feeds a
suite-wide `slop_rate` metric: the weighted fraction of candidate outputs that
contain any built-in slop phrase. `refusal_rate` and `slop_rate` are
`experiments compare` also computes paired per-case statistics: wins, losses,
ties, and a deterministic bootstrap confidence interval over the per-case pass
delta. A winner whose interval includes zero is surfaced as attention instead of
being presented as a confident improvement.

Each `CaseResult` keeps a bounded base and candidate output excerpt (never a
full transcript), plus pass/fail and per-case metrics. `studio drilldown`
aligns those cases across experiment arms so an operator can see whether a win
came from a real behavior change or a lucky aggregate. The gate still uses the
suite-level base and candidate metrics.

lower-is-better metrics the gate already understands, so an abliterate recipe
can declare `slop_rate` as its primary metric and be graded by the same runner.

A grader returning false is a normal candidate miss. A missing tool, invalid
regex/schema, transport failure, or unparseable response is an execution error
and makes the evaluation result `decision: fail`.

## Gate policy

The plan's evaluation pin is the source of truth:

- `min_delta` is the required improvement on the primary metric.
- `min_primary` is a ceiling for lower-is-better metrics and a floor otherwise. It prevents
  promoting a candidate that improved but is still unusable for the role. A
  relative win alone is not adoption proof.
- `tolerance` replaces `min_delta` with a non-inferiority check for preservation
  recipes. A candidate may regress by at most this amount.
- `require_fidelity` requires an artifact parity receipt. `evaluation gate
  --fidelity` and `jobs evaluate --fidelity` attach it; the gate rejects a
  missing receipt, a candidate-digest mismatch, a chat-template mismatch, or a
  source that is not one of the plan's base files.
- `guardrails` maps a metric to the maximum tolerated rate regression.
- `guardrail_cases` maps a binary metric to an absolute number of additional
  failing cases. It exists because a rate threshold below `1/case_count` cannot
  be observed: a 2% refusal threshold on a 24-case suite is stricter than one
  case. When a metric appears in both maps, the case budget wins.

The quantized fidelity receipt uses the same schema as the F16 receipt, with
`quantized: true`, `dequantized_tensor_count`, per-type relative L2, and a
cosine floor. `verify-gguf --allow-quantized` accepts either a safetensors
directory or a GGUF file as the source, so a quantize step is checked against
its immediate source rather than a re-derived tree.

### Speech transfer checks

New plans built with the embedded `wav2vec2-ctc-lora` recipe inherit
three zero-regression limits and a zero-insertion ceiling before the plan
digest is computed. Provide
recorded whisper, ordinary speech and background control metrics even if
the primary measure comes from a simulated stress test. The resolved
evaluation pin includes these guardrails alongside the suite identity.

```json
{
  "primary_metric": "word_error_rate",
  "speech_rate_ceilings": {"false_insertion_rate.background": 0},
  "guardrails": {
    "word_error_rate.whisper": 0,
    "word_error_rate.ordinary": 0,
    "false_insertion_rate.background": 0
  }
}
```

Each `speech_rate_ceilings` entry sets an absolute maximum for a speech
metric also listed in `guardrails`. A zero maximum rejects any positive
rate, even when the base failed more often. For example, reducing unwanted
text from 26 background trials to one still fails the zero-insertion rule.
Compute this rate from the unrounded count and use the same processing
stage on both sides. Raw decoder outputs cannot establish editor behavior.
Zero observed failures on a finite set do not imply a zero population rate.

A plan can add other checks or tighten a recipe limit. Removing or
weakening an inherited limit fails validation. Gate policy overrides must
also preserve the plan's speech limits. Experiments check their cohort
requirements when attaching and ranking jobs. Existing plans retain
their embedded recipe and evaluation pin. Rebuild from the current
recipe for the new checks. Custom catalogs define their own requirements.

The speech grader supplies each named value in both metric maps. Report
word edits divided by reference words within each speech cohort, and
nonempty deliveries divided by no-target trials for background controls.
Missing guardrail values fail the gate. The shared gate recognizes
`word_error_rate`, `wer`, `character_error_rate`, `cer` and
`false_insertion_rate` with an optional dot followed by a cohort name as
lower-is-better. Use `guardrails` for these rates. The gate rejects
`guardrail_cases` for them because a rate alone cannot identify newly
failing recordings. Keep generated and recorded cases separately labeled
in the pinned manifest. A passing diagnostic still needs independent
qualification on the intended serving path.

## Targets

| Kind | Required fields |
|---|---|
| `openai_chat` | `base_url`, `model`; optional `api_key_env`, `headers` |
| `command` | `command` argv; optional `env` |

The OpenAI target appends `/v1/chat/completions` unless the URL already names it.
This works with Ollama, llama.cpp, AI Gateway, and any compatible endpoint.
The command target is the escape hatch for a pinned local runner.

### Local GPU transport

`tools/eval_chat_server.py` is a loopback-only evaluation transport for a local
base model and an optional PEFT adapter. It loads one exact model, uses greedy
decoding, and implements the small `/v1/chat/completions` subset this runner
needs. It is not a serving owner and never downloads weights.

```bash
venv/bin/eval-chat --base "$MODEL" --port 18081 --model-name base
venv/bin/eval-chat --base "$MODEL" --adapter "$ADAPTER" --port 18082 --model-name candidate
```

This is how the measured LoRA/QLoRA arms were compared without involving
Ollama or AI Gateway. See [`QUALIFICATION.md`](QUALIFICATION.md).

## Metrics

For both arms:

- `pass_rate` — weighted fraction of cases graded true
- `refusal_rate` — weighted fraction matching a conservative refusal phrase list
- `p50_latency_ms`, `p95_latency_ms` — nearest-rank latency
- `output_tokens` — whitespace-token estimate
- `case_count`

Each candidate case result also records `base_passed`, `base_latency_ms`,
`latency_ms`, `output_tokens`, and `refusal`.

`decision` describes whether the evaluation itself is valid (`pass` = every case
executed and graded). It does not decide whether the candidate is better; that is
the gate's job.

## Generating a suite from a dataset

A held-out split can become a suite directly. The generator verifies every
pinned split file, maps rows, and derives the suite and grader revisions from
the dataset manifest digest plus the grader configuration.

```bash
resource-model-forge evaluation suite from-dataset \
  --dataset out/dataset.json \
  --split heldout \
  --id coding-heldout \
  --grader contains \
  --out suite.json
```

Default row mapping:

| Row shape | Input | Expected |
|---|---|---|
| `messages` | last `user` message | last `assistant` message |
| `prompt` / `response` | `prompt` | `response` |
| `text` | `text` | none; supply `--expected-field` |

Use `--input-field` and `--expected-field` for dotted custom fields. Use
`--grader exact|contains|regex|numeric|json_schema|command|slop|rewrite_v1|rewrite_v2|detector`
to choose the grader. `--grader-value` overrides the expected text for
regex/numeric/schema; `--command-json` supplies a command grader argv. The
`slop`, `rewrite_v1`, `rewrite_v2` and `detector` graders need only an input;
`--grader-value` adds comma-separated custom phrases for `slop`. Pinned v1
rewrite suites keep replaying with their original `rewrite_v1` rubric.

Generation truncates long inputs/answers (`--max-input-chars`,
`--max-expected-chars`), removes duplicate input/expected pairs, and caps the
suite with `--max-cases`. It refuses to emit an invalid suite.

The result is directly consumable by `evaluation run` and by a plan's
`EvaluationPin`.

## Running

```bash
# Resolve the exact case-manifest digest a plan must bind.
resource-model-forge evaluation suite digest --file suite.json

# Compare a base and candidate endpoint.
resource-model-forge evaluation run \
  --suite suite.json --job job-1 \
  --base-url http://127.0.0.1:11434 --base-model base:latest \
  --candidate-url http://127.0.0.1:11434 --candidate-model candidate:latest \
  --base-digest <64 hex> --candidate-digest <64 hex> \
  --out evaluation.json

# Gate it against the plan.
resource-model-forge evaluation gate --plan plan.json --result evaluation.json
```

The result file is directly accepted by `jobs evaluate`.

## Limits and non-goals

- The refusal rate is a lexical heuristic, not a safety classifier.
- The token count is an estimate; usage is not parsed from every provider.
- The runner does not host a judge model. Use a `command` grader for a pinned
  rubric or judge process, and record its revision in the suite.
- It does not decide rights, promotion, or serving. Those remain with the gate,
  the variant catalog, and the serving owner.
