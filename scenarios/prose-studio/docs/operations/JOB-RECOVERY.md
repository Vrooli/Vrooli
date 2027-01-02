# Interrupted job recovery

An interrupted training run can request one reviewed resume from a verified
checkpoint. Studio never restarts a run from scratch and never resumes
automatically on its own. Forge remains authoritative for the checkpoint,
attempt count and queue.

## Checks before resume

`GET /api/v1/models/jobs/{job}/resume` returns the current cause, remedy and
checks without changing state. `POST` with the same path queues one reviewed
resume only when every check passes:

- The Forge state is `interrupted`, with attempt below the reviewed retry limit
  (one reviewed resume for an unchanged interrupted local job).
- The newest `checkpoint-*` or `step-*` directory under the plan output is a
  readable, non-empty, symlink-free checkpoint. Jobs with no checkpoint fail
  closed and are told to start a fresh run.
- The reviewed plan SHA-256, snapshot digest/identity, rights receipt and
  hardware fit still match the stored review binding.
- The stored review is unexpired (at most 24 hours old and inside any reviewed
  `by` bound).
- The reviewer supplies the exact confirmation
  `I reviewed the checkpoint and timing and authorize resuming this job`, the
  current plan SHA-256, a run estimate, reclaim consent and timing choice.

Only a generic interruption or a disk refusal after the volume has room is
resumable. Distinct causes get distinct remedies and are not resumed:

| Cause | Remedy |
| --- | --- |
| `disk` | Free space on the training volume, then review and resume. |
| `out_of_memory` | Reduce batch size or change the recipe; prepare a fresh plan. |
| `corrupt_checkpoint` | Start a fresh run or prepare a new plan. |
| `tool_drift` | Re-pin and verify the Forge toolchain, then prepare a fresh plan. |
| `invalid_rights` | Review rights or restore permission, then prepare a fresh plan. |
| `deterministic` (failed) | Inspect the Forge failure receipt and prepare a new plan. |
| `no_checkpoint` | Start a fresh run; a missing checkpoint cannot be resumed. |

## Queueing and recurrence

Studio records the reviewed resume intent in `training_resume_reviews` before
calling Forge, then queues the deferred run with `--verify-digests` and the
reviewed timing bounds. Forge's deferred runner resumes an interrupted job from
its latest checkpoint. A repeated request with the same idempotency key returns
the queued receipt; a different key or a second attempt is refused with HTTP
409. A failed Forge call records `failed` so the same reviewed request can be
retried after inspecting the ledger. A resumed job that interrupts again has
used its bounded retry and requires a fresh plan.

Withdrawal blocks recovery through the same snapshot/rights checks and a
separate revoked check. No raw manuscript text is stored in recovery records.
