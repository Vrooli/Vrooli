# Tarazed operations

Run commands from `scenarios/image-tools`. The lifecycle name is `image-tools`. For a packaged app use the [desktop guide](DEPLOYMENT.md).

## Start / Stop / Status

Use `make setup` on first install or after a dependency change. The lifecycle owns the API, UI, ports, and logs.

```sh
make start
vrooli scenario wait image-tools
```

Trust the exit code from `wait`. Use `make status` for a snapshot and `make logs` for recent startup messages. After a planned `make restart`, run `vrooli scenario wait image-tools` once. Use `make stop` for shutdown. Keep home listeners on loopback. A phone uses the authorized tunnel.

Check the restart command's result as well. The lifecycle can decline a replacement build while the previous installation stays healthy. After a successful restart, run `make verify-running` to check the build identity, served files and browser layouts. The [testing guide](../internal/TESTING.md#browser-evidence) explains how to check a specific release.

## Common Incidents

| Symptom | First check | Action |
|---|---|---|
| Startup or browser failure | Check the assigned ports, logs, and [health response](OBSERVABILITY.md#health). | Resolve a missing dependency, invalid mode, or unwritable storage before restarting. Leave process and port repair to the lifecycle. |
| Wrong or missing library | Check `GET /api/v1/access`, the installation and current owner. | Exit Guest view with the owner's code if appropriate. Reconnect a linked disk. Avoid importing into a different owner by mistake. |
| Work does not start | In Activity check the schedule and admission message. In This computer check machine capacity. | Resume paused work, wait for the scheduled time, or resolve the named capacity or model requirement. Increasing worker counts cannot create memory. |
| Model unavailable | Run `image-tools models doctor` and `image-tools backends doctor`. | Check enabled state, weight integrity, backend support and disk headroom. Install an approved model with `image-tools models install MODEL_ID`. A CPU route depends on the selected operation and model. |
| Send out blocked | Inspect the decision and any missing agreement or review. | Follow [permissions](../reference/permissions.md). Restore a failed checker before trying again. Never distribute a pending file directly. |
| Paid work stopped | Inspect the job, its Gateway evidence, the owner's permissions and spending limits. | Reconcile an uncertain charge before another submission. A spending limit does not authorize a purchase. |

## Restarting with jobs in flight

Record the job IDs and caller before a restart. The drain waits for computing work. A waiter or watcher may receive `unavailable` while the actual job continues. Read the same ID with `image-tools jobs get JOB_ID` after startup.

| Work at shutdown | Recovery |
|---|---|
| Queued or admitting | [Recovery](../../api/internal/jobs/manager.go) restores registered resumable operations from their stored payload and caller. A pause or future start still applies. Admission releases its leases before requeueing. |
| Restartable model or adapter download | Returns to the queue. The same revision can reuse staged bytes within the staging grace period, two hours by default. |
| Running computation | May finish during drain. Interrupted work fails with `interrupted by server restart`. An automatic replay could repeat a charge or write. |
| Inline task or test-mode job | Cannot resume. An unfinished task fails as interrupted. |

Use `image-tools jobs cancel JOB_ID` for eligible work, then `image-tools jobs wait JOB_ID` to observe its terminal state. A cancelled request can still have billed work.

## Backup / Restore

For a move to another computer, use the library backup in **Settings**. Connect disks containing linked originals before backup. The private ZIP includes active, private and trashed media. It preserves edits and turns linked originals into managed copies on restore.

1. Identify the source with `image-tools library list`. Download `GET /api/v1/library/libraries/{id}/backup` as the owner.
2. On the destination choose an empty collection. Submit the raw ZIP to `POST /api/v1/library/libraries/{id}/restore` with `Content-Type: application/zip`. HTTP 409 protects populated collections.
3. Compare asset, album, subject and step counts. Open an original and its edited version. Keep the source until the [restore checks](../reference/library.md#move-to-another-disk-or-computer) pass.

Access codes, grants, model installs, running jobs and biometric observations are outside that archive. Retain separately owned custom models, adapters, licenses and other irreplaceable files. For full installation recovery, preserve the complete declared data root, including `image-tools.db`, its SQLite side files and `blobs/library`, in one consistent snapshot. Quiesce writers before a filesystem copy. A lone database file can omit committed WAL changes. Protect legacy copies and backups as carefully as originals.

## Maintenance Tasks

- Inspect `image-tools models storage --json` and `image-tools models offload` before choosing any removal. The latter previews candidates by default. Inspect `storage-manager storage inventory --json` and `storage-manager cleanup providers --json` for broader disk pressure.
- Treat the `image-tools-job-blobs` cleanup provider as a separate governed operation. Review its exact preview before an approved apply. Output cleanup excludes models, adapters, source inputs and caller-managed files. Preserve needed results before expiry.
- Use `make test` for the scenario suite. `make library-recovery` exercises interrupted import and restoration on synthetic data. Check available storage first. See [performance](../internal/PERFORMANCE.md).
- After changing the tool declarations, run `make capability-gen`. Refresh route descriptions with `make endpoints`. Use `(cd ui && pnpm strings:gen)` after locale changes.

## Escalation

Record the version, observed time, installation mode, operation, state, failure kind and sanitized diagnostics. Omit private images, prompts, full paths, tokens and license files. Check the [troubleshooting guide](../guides/troubleshooting.md) and [known issues](../internal/PROBLEMS.md) for the owning component.
