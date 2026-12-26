# Rehearse a Device Control restore

Start with a **private, disconnected copy**. A valid SQLite file can still
point to missing workflows, recordings or external projects. Keep the last
known good copy and its receipts until the replacement passes these checks.
Leave Device Control, scheduled jobs, device input and delivery disabled in
the recovery environment.

## Choose one recovery point

1. Record the instance, retained release ID, database digest, original
   absolute data root and snapshot times. Use the [data inventory](../concepts/DATA.md)
   and [storage entries](../../.vrooli/service.json) to identify the actual
   paths. The database and the artifact root can live in different places.
2. In Data Backup Manager, match each target, destination and snapshot ID.
   Check the exact path behind each target. Use the owner's
   [recovery drills](../../../data-backup-manager/docs/operations/DRILLS.md)
   or [verified restore](../../../data-backup-manager/docs/operations/RUNBOOK.md#verify-the-recoverability-gate)
   for those snapshots. A registration or completed backup alone establishes
   no restore result.
3. Use the owner's privileged restore procedure to materialize approved copies
   under a fresh private directory on the recovery machine. Never use an
   installed data directory as the destination. Keep the independent source
   receipt for comparison. Avoid mixing an older database with newer files.

| Component | What to recover and check |
| --- | --- |
| SQLite | Use a standalone copy produced by the SQLite backup API. If the snapshot contains a WAL, recover the matched set in isolation first. Never discard a journal to make a check pass. |
| Projects | Restore the project tree, including workflows, versions and assets. A project indexed outside this tree needs its own owner's recovery receipt. |
| Recordings | Match each execution to its result and timeline. Preserve the related artifacts. The browser owner also validates its inventory and media. |
| Native evidence and captures | Verify each target independently. The evidence target is the narrow `evidence/` directory. Check the owning session, lease and integrity receipts before using media. |
| Session profiles and protected material | Keep sealed. Use the authorized credential and profile recovery procedures separately. Never expose them to a general file checker or copy them into a diagnostic report. |

## Check the restored index

Run the [read-only verifier](../../ops/verify_recovery.py) from the checkout
on Linux with Python 3.11 or newer. Supply a standalone database under a
private directory, its independently recorded SHA-256, and the restored
project and recording directories. Use absolute scratch paths. The original
data root is a **path label** used to map the stored references.

```sh
python3 -B scenarios/device-control/ops/verify_recovery.py \
  --database "$SCRATCH/database/device-control.db" \
  --sha256 "$SOURCE_DATABASE_SHA256" \
  --original-data-root "$ORIGINAL_DATA_ROOT" \
  --projects "$SCRATCH/projects" \
  --recordings "$SCRATCH/recordings"
```

The verifier checks the digest before and after, SQLite integrity and
foreign keys, row counts, selected active-work markers and indexed file
metadata. It uses the project-relative filenames and canonical execution
directories. It never opens an artifact body, follows an external project,
starts work or writes a Data Backup Manager receipt.

| Exit | Decision |
| --- | --- |
| 0 | Indexed references passed. Compare counts with the source receipt and continue the separate target and media checks. |
| 1 | Stop. Check the private paths, standalone SQLite copy, digest, schema and foreign keys. Retain the original for investigation. |
| 2 | Review the aggregate exceptions below. Keep recovery offline until each has a disposition. |

- **Active markers.** Check current Workbench schedules, pending and running
  occurrences, unfinished program and release runs, and any imported schedule
  markers. A disabled historical schedule does not disable a current job.
  Resolve outstanding work with the relevant owner before enabling dispatch.
- **Missing, empty, unsafe or wrong size.** Confirm the matching target and
  restore point. Reject links and paths outside the approved roots. A
  `timeline_only` result still needs review even if a replay is possible.
  Compare the separate `timelines` counts with the writer’s inventory. Older
  executions may have only a result. A summary can omit attachments, so
  confirm the original inventory before accepting a missing timeline.
- **External or outside the project store.** Obtain the project's own backup.
  A project-independent ad hoc index has no backing workflow file.
- **No reference.** Check the execution receipt and original inventory. A
  run can finish without writing a result. Never invent a path.
- **Older rows.** Compare IDs with the protected source and the applicable
  [retention policy](../../api/browser/services/retention/retention.go).
  Terminal status, protections, completion time or start time, and storage
  pressure matter. Age alone cannot explain a missing file.
- **Active markers.** Reconcile recorded work with its owner. Do not replay
  a lease, browser control, scheduled action, billing attempt or uncertain
  external effect from a copied database.

## Prove the retained runtime can start

The capture receipt proves which bytes were saved. A successful restore also needs a working CLI, a runtime built for that host and a matching state snapshot. Exercise the same lifecycle owner and compiler settings on a separate instance. Keep the recovery database and external effects isolated.

1. Start with a working source deployment in the rehearsal instance. Capture it with `make retain-runtime` from the scenario directory, supplying its absolute `RUNTIME_SOURCE` and `VARIANT`. Save the release ID and source runtime identity.
2. Rehearse `vrooli scenario restart device-control --instance "$variant" --path "$root" --runtime-release "$release" --expected-runtime-release source`. Run `vrooli scenario wait device-control --instance "$variant"` once. Check the selected release, resolved host paths, sidecar identity and health.
3. Open a fresh private workspace. Run one disposable browser action and inspect its result. Confirm an expired grant cannot continue.
4. Reverse the selection with `--runtime-release source --expected-runtime-release "$release"` on the same instance. Wait once and recheck the source identity. A changed selection requires investigation before retrying.

A failure to resolve the runtime home requires a fresh build with the matching lifecycle owner. Keep earlier captures for evidence. Exclude untested captures from the rollback list.

## Before any replacement

Keep counts, hashes, timestamps and unresolved categories in the private
rehearsal receipt. Record which components were independently verified.
Legacy two-owner migration is a separate [offline operation](../concepts/DATA.md).
Do not run it against an already combined database.

For a separately authorized replacement, follow the [runbook](RUNBOOK.md)
and [deployment checklist](DEPLOYMENT.md). Drain the selected instance,
preserve its complete rollback set, and check that the released code and
restored state contract match. After the owner starts the replacement,
verify the counts again and exercise an isolated local sample before
resuming work. On a mismatch, keep work paused and return to the last
verified set through the same owner.
