# Experiments and comparison

An experiment is a controlled comparison: several arms share one base model and
one held-out evaluation contract. The experiment layer does not train, route, or
promote anything by itself. It proves that the arms are comparable, ranks the
arms whose own gate passed, and writes a durable comparison receipt.

The typical use is choosing between techniques on the same base:

- `lora-sft` on your own traces;
- `abliterate-noslop` for filler and sycophancy;
- `qlora-sft` under a tighter GPU budget;
- `merge-lora` after an adapter.

## Commands

```bash
# Start from the first arm's plan (its experiment id is the default)
resource-model-forge experiments create \
  --job job-lora \
  --description "LoRA vs abliterate on Qwen3 4B"

# Attach a second comparable arm
resource-model-forge experiments add-arm \
  --id exp-workflow-1 \
  --job job-noslop

# Rank every arm whose own gate passed
resource-model-forge experiments compare --id exp-workflow-1

# Promote the winner (re-checks the gate, then promotes)
resource-model-forge experiments promote --id exp-workflow-1
```

`experiments promote --job ID` promotes a specific eligible arm instead of the
ranked winner. An unattached or ineligible job is refused.

## Comparability

An arm can join only when:

- its plan names the same experiment id;
- its base digest matches the experiment's base;
- its role matches the experiment's role;
- its evaluation suite id, revision, case-manifest digest, grader revision,
  split, and primary metric match.

The dataset may differ, or be absent. That is deliberate: comparing a
dataset-trained LoRA with a dataset-free abliterate run is exactly the useful
case. The base and the held-out suite are the controlled variables.

## Eligibility and ranking

An arm is eligible only when:

- its evaluation decision is `pass`;
- its own plan gate passes (primary improvement and guardrails);
- its job is `evaluated` or `qualified`.

Ineligible arms stay in the report with the reason. The winner is the eligible
arm with the best primary metric, using the metric's direction (`slop_rate`,
`refusal_rate`, latency, and cost are lower-is-better). Ties break on arm id.

## Receipt

`experiments compare` writes:

```
<data-root>/experiments/<id>.comparison.json
```

The comparison includes every arm's gate, metrics, eligibility, error, the
ranking, the winner, and a content digest that excludes generation time. The
digest is stable for the same evidence, so a comparison can be cited from a
model card or a review.

## Operator studio

```bash
resource-model-forge studio report
resource-model-forge studio report --format json
resource-model-forge studio report --format html --out model-studio.html
```

The report is read-only. It aggregates jobs, experiments, current role variants,
serving plans with apply/rollback receipts, and an attention list: stuck jobs,
evaluated winners that are not qualified, qualified jobs that are not promoted,
unapplied serving plans, and experiments without an eligible winner.

## Boundaries

- It does not run an arm; use `jobs run`.
- It does not grade an arm; use `evaluation run` and `jobs evaluate`.
- It does not promote an arm whose gate no longer passes.
- It does not activate a serving policy; use `variants serve-plan` and the
  serving owner's review.
- It does not compare different bases or different suites.
