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
