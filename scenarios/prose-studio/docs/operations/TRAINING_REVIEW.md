# Training review reservation and stale-review recovery

Prose Studio binds each training submission to the exact private state the
operator reviewed. Replaying the same request returns the recorded queue
receipt only when the current plan, snapshot, rights and timing terms still
match. Otherwise the server rejects the request with HTTP 409 and a field diff.

## What the review hash binds

The stored reservation records a stable hash over these fields:

| Part | Bound fields |
| --- | --- |
| Forge plan | `planSha256`, pinned plan job, recipe, capacity and base model revision |
| Dataset snapshot | snapshot manifest path, corpus, revision, row digest and the dataset manifest digest/identity |
| Rights | dataset rights receipt SHA-256 and revision, confirmation, license, normalization, reviewer, rights uses and plan/manifest rights pins |
| Destination | base/adapter output path, format and kind |
| Window | immediate start flag and `after`/`by` bounds |
| Retry terms | reviewed retry limit (one reviewed resume for an unchanged interrupted local job) |
| Costs | reviewed run estimate, approved reclaim and planned capacity peaks |

The exact confirmation `I reviewed the plan and authorize training` and
`planSha256` remain required. The review hash does not replace owner authority,
Forge `plan_sha256` verification, capacity admission or rights checks.

## Replay, stale review and changed context

- A first submission validates that the plan still matches the reviewed digest,
  the snapshot is active, the rights receipt is confirmed and its SHA-256 matches
  the plan/manifest rights pin.
- A repeated request with identical bound fields returns HTTP 200 with the job ID,
  queue ID and queue status. It does not create a second queue entry.
- A repeated request whose bound context changed returns HTTP 409, `stale: true`
  and `diff` mapping each changed field to `{from, to}`. No queue submission is
  made and no grant is widened.
- A withdrawal or revocation is detected as a changed `snapshotRevoked` field
  and rejected. A missing receipt, manifest or plan fails closed.
- Legacy reservations that stored only a body hash are treated as unbound and
  rejected with a `reviewBinding` diff instead of being silently replayed.

Example stale response:

```json
{
  "error": "The training review is stale. Review the changed fields and authorize training again: runEstimate",
  "stale": true,
  "diff": {
    "runEstimate": {"from": "15m", "to": "20m"}
  }
}
```

## Operator recovery

1. Preview the job again with `POST /api/v1/models/jobs/run` and `dryRun: true`.
2. Inspect every changed field in `diff`; refresh the plan, snapshot or rights
   review as indicated.
3. If the plan changed, prepare and review a new plan instead of reusing the old
   job. If only the run estimate, window or reclaim choice changed, re-submit
   with the original exact confirmation and the current plan SHA-256.
4. For withdrawn rights or a changed receipt, review the corpus and rebuild the
   snapshot before preparing again. Do not edit the private receipt to match an
   old plan.

The review fields are stored with the submission intent in `training_jobs`; no
raw writing text is included in diffs or logs.

## Comparison diagnostics acceptance

The blinded comparison diagnostics screen has an opt-in real browser
acceptance check. It requires a built UI, a retained read-only rejected Forge
job and its matching redacted evaluation. Both `MODEL_FORGE_ROOT` and
`PROSE_STUDIO_COMPARISON_REPLAY` are required; the check fails closed when
either is missing, when the evaluation job ID does not match, or when the
retained plan or dataset manifest reference is unavailable. There is no mock,
intercept or fixture fallback.

From the repository root, run it with operator-supplied paths and retained job ID; there is no host default path or job ID. `MODEL_FORGE_ROOT` must be an absolute retained root, the redacted evaluation `job_id` must equal `PROSE_STUDIO_COMPARISON_REPLAY`, and the pinned plan at `MODEL_FORGE_ROOT/work/prose-studio/<job-id>/pinned.json` plus its absolute dataset manifest reference and `dataset.json` must still exist:

```sh
cd scenarios/prose-studio
MODEL_FORGE_ROOT="/absolute/path/to/retained-model-forge-root" \
PROSE_STUDIO_COMPARISON_REPLAY="<retained-job-id>" \
CHROMIUM_BIN="/path/to/chromium" \
python3 -B scripts/check_comparison_diagnostics.py \
  ui/dist "/absolute/path/to/comparison-diagnostics-output" \
  --evaluation "/absolute/path/to/redacted/evaluation.json"
```

The check starts a disposable local server and creates an empty corpus titled
`Prose Studio author guide` through the real API. It attaches the retained Forge
job only inside that disposable database; the retained job, pinned plan,
dataset manifest reference and evaluation are read-only. It never creates the
`Field journals` demo corpus, and all writes stay in a temporary directory
owned by the check.

At 1440px, 390px and 320px the check reads the redacted evaluation into memory
and prints only aggregate counts. It verifies the real comparison handler
response matches those aggregates, the response remains blinded, held-out
reading text renders, identical readings render once with only Tie and Reject
both, reload keeps the payload, case order and rendered readings stable, no
promotion, receipt or vote request is made, the layout stays horizontally
contained, and the disposable database keeps the locked readings with zero
votes and zero promoted voices. Passing database checks print the `readings=`,
`votes=` and `voices=` counts; the reload check prints a `RELOAD PROOF` line.
Screenshots use `{width}-comparison-diagnostics-compact.png`,
`{width}-comparison-diagnostics.png`, and `{width}-check-summary.png`.
