# Withdrawal and lineage

Withdrawing a sample denies new training builds, starts, evaluation, promotion and
private inference for the snapshots that provably contain that sample identity.
The sample text and original audit remain intact; withdrawal never erases words
already generated.

## What is affected

- **Snapshots.** Studio reads each frozen membership receipt before revoking it.
  A snapshot is revoked when its receipt names the withdrawn sample. A readable
  receipt that proves the sample is absent stays active, so unaffected revisions
  and other writing sets keep working. If the receipt is missing, malformed or
  outside verified Forge storage, Studio fails closed and revokes that snapshot,
  then records the unresolved receipt cleanup.
- **Bindings and replay keys.** Draft bindings and binding replay receipts for
  affected jobs are cleared. Preparation and preview replay keys for the set are
  invalidated, uncommitted preview chunks are removed, and a repeated preview
  returns an expiry/conflict error instead of stale accepted rows.
- **Jobs and adapters.** Jobs linked to affected snapshots are reconciled with
  Forge and the capacity queue. Scheduled, held, running and resumable jobs get a
  capacity `job-cancel` when the queue still holds them, then a Forge
  `jobs cancel`, followed by status readback. Affected artifact digests are
  labeled quarantined in the audit record.

## Stop confirmation

Studio reports `stopped` only when the Forge ledger confirms cancellation and,
for a job still in the capacity queue, the queue confirms `finished`. If the
status, queue stop or ledger transition cannot be confirmed, cleanup records
`stop-unverified` with the reason and no verified timestamp. A running trainer is
never described as stopped from a ledger transition alone. Unaffected jobs are
not cancelled.

## Audit and recovery

Withdrawal writes append-only rows to `training_withdrawal_audit`: one
`withdrawn` event with lineage proof, affected bindings, invalidated previews,
replay counts, unresolved cleanup and retention, plus one `cleanup` event per
affected job. Original permission receipts are renamed to
`permission.json.withdrawn` and are never overwritten. All revocation state and
audit rows are stored in SQLite, so they survive a Studio or host restart.

To verify after an uncertain stop:

```sh
resource-model-forge jobs get --json JOB_ID --root "$MODEL_FORGE_ROOT"
vrooli capacity queue --json
prose-studio training status JOB_ID --json
```

`jobs/{job}` includes the latest `withdrawal` cleanup record when one exists.
If it shows `stop-unverified`, inspect Forge and capacity state, resolve the
reported cause, then repeat the sample withdrawal to retry the same verified
cleanup path. Do not resubmit a job for a withdrawn sample.

Affected adapters remain unavailable through the revoked snapshot lineage and
detached bindings. No destructive purge or file deletion is performed by this
operation; show affected copies, backups and retention separately before any
irreversible action.
