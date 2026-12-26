# Datasets

Model Forge builds an immutable dataset from a spec, not from an ad-hoc folder.
The output is a `dataset.json` manifest with rights, scrub facts, split hashes,
and exact byte/digest pins that a plan can bind.

Rights uses are purpose-specific. Add `model_training` when the source permits
training; `local_inference`, monetized/hosted inference, and redistribution each
remain separate permissions. A training grant does not imply rights to serve
or redistribute the resulting weights or source media.

## Ingestion

`datasets ingest` normalizes real sources into canonical JSONL rows before a
build. It is the adapter layer: each source is typed, path-pinned, and recorded
in an ingestion report. The builder still owns deduplication, scrubbing, and
splits.

```json
{
  "schema": "model-variant-ingest-spec/v1",
  "id": "coding-traces",
  "revision": "0123456789abcdef0123456789abcdef01234567",
  "source": "operator-owned repository history and agent runs",
  "license": "Apache-2.0",
  "rights": {
    "ref": "/abs/path/dataset-rights.json",
    "sha256": "<64 hex>",
    "license": "Apache-2.0",
    "classification": "unrestricted",
    "uses": ["model_training"]
  },
  "output_dir": "/abs/path/ingest/coding-traces",
  "sources": [
    {
      "kind": "git",
      "path": "/abs/path/repo",
      "since": "12 months ago",
      "mode": "commit_message",
      "max_commits": 500
    },
    {
      "kind": "agent_manager",
      "path": "/abs/path/scenarios/agent-manager/data",
      "runner_types": ["claude-code"],
      "split_turns": true
    },
    {
      "kind": "text",
      "path": "/abs/path/docs",
      "extensions": [".md", ".mdx"]
    },
    {
      "kind": "command",
      "path": "/abs/path/repo",
      "command": ["/abs/path/pinned-exporter", "--jsonl"]
    }
  ],
  "build": {
    "split": {"train": 0.8, "dev": 0.1, "heldout": 0.1},
    "scrub_mode": "reject",
    "license_reviewed": true,
    "reviewer": "operator"
  },
  "provenance": {
    "source_kind": "operator",
    "source": "repository and run harvest",
    "confidence": "high",
    "observed_at": "2026-12-04"
  }
}
```

```bash
resource-model-forge datasets ingest --spec ingest-spec.json --build
```

Outputs:

- `rows.jsonl` — canonical, deduplicated rows sorted by id
- `ingest-report.json` — per-source counts, pages, events, skipped rows, duplicates, row digest
- `events-cursor.json` — per-run event cursors, when `agent_manager_events` is used
- `dataset-spec.json` — the exact builder input, retained for reproducibility
- `dataset/` — the built manifest and split files, when `--build` is used

### Adapters

| Kind | Reads | Produces |
|---|---|---|
| `git` | a git work tree, optionally since a date | commit-message examples (`prompt` = repository + changed files, `response` = subject/body) or capped diff examples (`mode: diff`) |

The git adapter records the commit SHA, date, and changed files. It never records
author email; `include_author: true` adds the author name for attribution. This
keeps an otherwise clean commit corpus from tripping the PII gate on every row.
| `agent_manager` | the documented durable run state under `runs/<id>/{meta.json,transcript.ndjson}` | user/assistant turns from Claude-style and Codex-style transcripts; tool results and thinking blocks are excluded |
| `agent_manager_events` | enumerated runs plus `agent-manager run events <id> --json` | the owner's actual message events, including operator prompts; tool output and evidence-only rows are excluded |
| `text` | files under a directory | one `text` row per valid UTF-8 document |
| `prompt_manager` | `prompt-manager skill list --json`, then each skill's inline content or `contentPath` | one `text` row per skill, grouped by skill or a chosen metadata field |
| `command` | a pinned argv, run with the source path as cwd | arbitrary JSONL rows; the extension seam for a source-specific exporter |

The durable transcript is a runner stdout capture. It is useful for assistant
behavior and tool evidence, but it often lacks the operator's prompt. Use
`agent_manager_events` when the Agent Manager API is available; it asks the
owner for the message events instead of guessing from stdout. Its command is a
template: `{run_id}` and `{after_sequence}` are replaced in every argv element,
and the default is `agent-manager run events <id> --json --limit 1000`.

```json
{
  "kind": "agent_manager_events",
  "path": "/abs/path/scenarios/agent-manager/data",
  "runner_types": ["claude-code"],
  "max_runs": 200,
  "run_ids": ["optional-explicit-run-id"],
  "command": ["agent-manager", "run", "events", "{run_id}", "--json", "--limit", "5000"],
  "page_limit": 5000,
  "max_pages": 50,
  "resume": true,
  "timeout_seconds": 120
}
```

Use `run_ids` when the API has runs that no longer have a durable run directory.
Otherwise the adapter enumerates `runs/*/meta.json` and respects `max_runs`.

Pagination is sequence-based. When `{after_sequence}` is absent, a non-zero
cursor is appended as `--after-sequence N`. `page_limit` defaults to the
command's `--limit`; the adapter continues while a page is full and stops on an
empty page, a short page, no sequence progress, or `max_pages`.

The adapter writes `events-cursor.json` under the ingest output directory. Set
`"resume": true` to continue each run after its recorded sequence; set
`after_sequence` to apply one explicit floor to every run. The report records
`pages`, `events`, and `last_sequence` per source, and a page-limit warning when
`max_pages` was reached before the run ended.

An incremental run (resume, after_sequence, or `allow_empty: true`) merges new
rows into the existing `rows.jsonl` instead of replacing it. `rows_added` and
`rows_retained` report the delta and the preserved set; an identical rerun is
byte-stable. `datasets ingest --build` skips the build when a run adds no rows,
so a scheduled resume never rewrites a dataset with zero cases.

Set `allow_empty: true` for a scheduled run that may legitimately find nothing.
Without it, zero rows is an error that catches a bad path or filter.

### Verify before a run

`datasets validate` is a schema check. `datasets verify` also checks the bytes:

```bash
resource-model-forge datasets verify --file /path/to/dataset.json
resource-model-forge datasets verify --file /path/to/dataset.json --fast
```

It requires every split file to be a regular non-symlink file with the exact
pinned length, re-hashes each file and the rights receipt, and prints the
manifest digest. `--fast` skips content hashes for a quick shape/size check.
Use the default before a training run; a same-size file edit is still drift.

### Prompt Manager skills

The `prompt_manager` adapter reads the operator-authored skill library through
the supported CLI. It is a text corpus, not a prompt/response pair set:

```json
{
  "kind": "prompt_manager",
  "path": "/abs/path/scenarios/prompt-manager",
  "max_skills": 200,
  "include_drafts": false,
  "folders": ["core", "local"],
  "tags": ["writing"],
  "group_fields": ["metadata.folder"],
  "timeout_seconds": 120
}
```

The default list command is `prompt-manager skill list --json`. Override
`command` with another argv that prints the same JSON array. A skill's inline
`content` is used when present; otherwise its `contentPath` must be a regular
non-symlink file inside the declared `path`. Content is capped at 4 MiB.

Each row carries `skill_id`, name, description, folder, tags, usage count, and a
relative content path. Skill text can contain examples with real addresses; the
builder's scrub gate handles them like any other corpus (`reject` by default,
`redact` only when explicitly chosen).

Every adapter sets a stable `group` value: one git repository, one agent run, one
text directory, one Prompt Manager skill, or one command source stays together.
The generated `dataset-spec.json` groups by `["group"]`, so a run or repository
cannot leak across train and held-out.

`group_fields` accepts dotted paths into the row, such as `metadata.commit` or
`metadata.run_id`. Use that only when those units are genuinely independent; a
finer group increases the number of training examples but weakens the guarantee
that near-duplicates stay in one split.

`agent_manager` and `agent_manager_events` require at least one user turn and one
assistant turn per row; a run with only assistant output is skipped rather than
trained as an orphan answer.

Ingestion never claims to scrub. It records what it read; the builder rejects or
redacts contaminated rows next.

## Spec

```json
{
  "schema": "model-variant-dataset-spec/v1",
  "id": "coding-traces",
  "revision": "0123456789abcdef0123456789abcdef01234567",
  "source": "operator-owned repository traces",
  "license": "Apache-2.0",
  "rights": {
    "ref": "/abs/path/dataset-rights.json",
    "sha256": "<64 hex>",
    "license": "Apache-2.0",
    "classification": "unrestricted",
    "evidence_url": "https://example.invalid/license",
    "uses": ["model_training"]
  },
  "output_dir": "/abs/path/datasets/coding-traces",
  "sources": [
    {
      "path": "/abs/path/raw/traces",
      "include": ["*.jsonl"],
      "exclude": ["*.holdout.jsonl"],
      "format": "jsonl",
      "group_fields": ["repo", "task_family"]
    }
  ],
  "pin_fields": ["image"],
  "split": {
    "strategy": "group_hash",
    "ratios": {"train": 0.8, "dev": 0.1, "heldout": 0.1},
    "salt": "coding-traces-v1"
  },
  "scrub": {
    "mode": "reject",
    "license_reviewed": true,
    "reviewer": "operator"
  },
  "provenance": {
    "source_kind": "operator",
    "source": "repository harvest",
    "confidence": "high",
    "observed_at": "2026-12-04"
  }
}
```

## Splits

`group_hash` (default) hashes the values of `group_fields`, so every row from one
repository/task family lands in exactly one split. This is the safe default: it
prevents a near-duplicate task from appearing in both train and held-out.

Include/exclude patterns accept `*`, `?`, and `**` for multi-segment matches.
Vendor/cache directories such as `.git`, `node_modules`, `__pycache__`, and
`.venv` are skipped during directory walks.

`row_hash` hashes each row ID. It is useful for synthetic or already-independent
rows, but it does not prevent group leakage.

For a pre-partitioned dataset, set `split.field` to a row field that already
contains `train`, `dev`, or `heldout`. The builder then honors that column and
skips hash assignment, so the caller cannot accidentally re-shuffle a curated
media split. Every row must carry a valid field value and that split must have a
positive ratio.

`pin_fields` names row fields whose string values are local files that must be
pinned into the split. This is how image and audio datasets bind the media they
reference: the split contains the JSONL manifest and every referenced file with
its own SHA-256 and byte length. Pinned media also participates in duplicate
detection, so two rows with the same caption but different images are distinct
samples while two rows pointing at the same image are duplicates.

For row-level tasks derived from commits, group by the commit id rather than by
repository area. The commit-file-risk builder emits a `commit` field and the
spec uses `"group_fields": ["commit"]`; every file row from one commit then
lands in exactly one split. Grouping only by area can put sibling files from the
same commit in both train and held-out, which leaks the answer.

Ratios must sum to 1. `train` and `heldout` must be positive. If a tiny dataset
leaves a requested split empty, the builder deterministically moves one group
from the largest split and records the rebalance in the report. If there are
fewer groups than requested splits, the build fails rather than leaking.

## Scrubbing

The builder detects:

- email, US SSN, phone
- credit-card-like numbers validated with Luhn
- JWT, private-key headers
- AWS access keys, GitHub tokens, Slack tokens, OpenAI-style keys
- assignment-shaped generic secrets (`api_key=...`, `token: ...`)

Modes:

| Mode | Behavior |
|---|---|
| `reject` (default) | Fail the build if any span is found; write nothing. |
| `redact` | Replace each span with `[REDACTED:<kind>]` and record counts. |

`allow_kinds` suppresses specific kinds. That is an explicit operator decision,
not a default.

A training dataset requires `license_reviewed: true`. The builder will not emit a
manifest that fails `modelvariant.ValidateDataset`.

Use the read-only scanner to inspect data before a build:

```bash
resource-model-forge datasets scan --json raw/rows.jsonl
resource-model-forge datasets scan --show-values raw/rows.jsonl
```

The default output omits matched values.

## Outputs

- `<split>.jsonl` — normalized, scrubbed, sorted rows
- `dataset.json` — the manifest a plan binds
- `build-report.json` — counts, duplicates, redactions, split sizes, rebalances

The build is deterministic: the same spec and sources produce the same rows,
split assignment, and content digest. `created_at` records when the build ran
and is excluded from the digest, so a later rebuild has the same identity. Row
order is sorted by ID and then source path.

## Commands

```bash
resource-model-forge datasets ingest --spec ingest-spec.json --build
resource-model-forge datasets build --spec dataset-spec.json
resource-model-forge datasets validate --file dataset.json
resource-model-forge datasets inspect --file dataset.json
resource-model-forge datasets pin --file dataset.json --split train
resource-model-forge datasets scan --json raw/rows.jsonl
```

## Task-quality commit datasets

A commit-subject dataset is only as meaningful as its labels. The repository's
history contains many low-information `area pN` subjects; training and grading
against those measures the ability to imitate a placeholder, not to write a
useful subject.

`build_commit_dataset.py --imperative-only` keeps subjects that:

- start with a known imperative verb (`add`, `fix`, `improve`, `harden`,
  `refactor`, `remove`, `document`, `test`, and similar);
- are 10–100 characters;
- do not contain a `pN` progress suffix.

The build is still grouped by top-level area so a held-out area never appears in
training. The measured `vrooli-commit-quality` dataset used 524 rows across 79
areas, with 433 train and 91 held-out rows. `--max-per-verb` prevents one verb
from dominating the split.

`--classification` turns the same rows into a closed-vocabulary task: the
response becomes one of `add`, `fix`, `update`, `refactor`, or `remove`, and the
prompt asks for exactly one label. `--max-per-label` keeps the class balance from
collapsing into `update`. The measured `vrooli-commit-type` dataset used 340
rows, 303 train / 37 held-out, with labels capped at 120. This is a useful
classifier target, but the label derives from the author's verb choice, so even a
good adapter has a subjective ceiling.

## Limits and non-goals

- A single source file is capped at 2 GiB.
- Ingestion caps are per adapter: `max_commits` for git, 1 MiB per text file by
  default, 64 MiB of command output, 32 MiB of events output per run, and 4 MiB
  per Prompt Manager skill.
- The builder does not call a PII model. It is deterministic pattern/checksum
  detection. `pii-detector` can be used as a stronger upstream scan by the
  operator, but its result is not silently substituted.
- The builder does not acquire data, assess copyright ownership, or decide
  whether a license permits monetized use. It records the operator's rights
  receipt and refuses to train without the attestation.
- It does not train. The output is the exact input a plan uses.
