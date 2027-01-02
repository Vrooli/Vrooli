# Task recipes

A **task recipe** is an objective, repeatable dataset + grader pair that a
transformation job can be held out against. It differs from a transformation
recipe: a transformation recipe says *how* to modify a model, while a task
recipe says *what behavior* the held-out suite measures.

## Commit-file-risk

`commit-file-risk` asks a model to triage one changed file in its commit
context and return exactly one JSON object:

```json
{"risk": "low|medium|high"}
```

This replaces the earlier commit-type classifier, which predicted the author's
verb from the diff. That target was not learnable to a production floor because
the label was a wording choice. The risk label is derived from *what changed*:

- **high**: the file's path or diff indicates auth, permissions, credentials,
  secrets, passwords, crypto, payment, billing, migrations, schema, database,
  SQL, destructive deletes, chmod/sudo, sandboxing, privilege, security, or
  policy; or the file deletes at least 80 lines.
- **medium**: the file is source code or a dependency manifest/lock, or the file
  changes at least 30 lines.
- **low**: documentation, tests, CI config, and small non-code changes with no
  high-risk indicators.

`needs_tests` was removed from the target after measurement: most commits in
this repository already carry tests, so the field was skewed and added little.
It remains a useful operator question, but not a balanced training target.

### Why the held-out suite is balanced

The natural repository distribution is about 63% source, 24% test, and 10%
docs, with very few dependency or CI files. An unbalanced suite would let a
model pass by always answering the majority class. `build_eval_suite.py`
therefore supports `--balance-field risk --balance-per N`, and the commit-risk
suite selects an equal number of low, medium, and high cases. The gate's
`pass_rate` is therefore a real class-balanced score, not a majority-class
artifact.

The split is grouped by **commit**, not by repository area. Every file row from
one commit lands in exactly one split, so a model cannot see a sibling file
from the same commit in training and the held-out score stays honest.

### Building it

```bash
python resources/model-forge/tools/build_commit_triage.py \
  --repo . --out rows.jsonl \
  --limit 3000 --max-files-per-commit 3 \
  --max-per-kind 4000 --max-per-risk 1200

python resources/model-forge/tools/build_eval_suite.py \
  --dataset dataset.json --split heldout \
  --grader resources/model-forge/tools/grade_commit_triage.py \
  --no-style --id commit-file-risk \
  --max-task-cases 300 --balance-field risk --balance-per 100
```

`grade_commit_triage.py` accepts one JSON object, tolerates markdown fences and
a short prose wrapper, and fails closed on a missing field, an extra field, or a
wrong value. `summarize_triage_eval.py` joins the result with the suite to print
per-risk accuracy and a confusion matrix; an overall pass rate alone can hide a
class that always fails.

### Optimized shape

The promoted run uses a compact prompt and a focused loss:

```bash
python resources/model-forge/tools/build_commit_triage.py \
  --repo . --out rows.jsonl \
  --limit 3000 --max-files-per-commit 3 \
  --compact-rubric --diff-chars 900 --max-prompt-files 20 \
  --max-per-kind 4000 --max-per-risk 1200
```

Plan overrides: rank 32, seq 1024, micro-batch 2, grad-accum 4, one epoch,
`performance.completion_only=true`, `gradient_checkpointing=true`,
`attn_implementation=sdpa`, `tf32=true`. This measured **2.314 rows/s**, 19.5
minutes, 9.08 GiB reserved, and **0.8667** balanced accuracy.

The evaluation uses one process instead of two HTTP servers:
`tools/eval_adapter_inproc.py` loads the base once, generates base outputs,
attaches the adapter in place, and generates the candidate. It halves evaluation
memory and removes server startup.

### Production use

The promoted compact model serves the `review.local.commit-file-risk` role
through the normal variant catalog and serving projection. The intended
workflow is review triage: flag high-risk file changes, route them to a stronger
reviewer, and keep low-risk documentation/test changes moving. It is not an
autonomous merge gate; the operator still owns the review decision.
