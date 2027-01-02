# Workspace portability

In Personal Planner, open **Settings → Workspace data**. Download a
workspace backup before a move. Store the file privately because it contains
your notes, promises and actuals. To recover a workspace, open an empty
destination through Vrooli and select the JSON file. Review its counts, timezone and
any unfinished focus sessions, then choose **Restore this backup**.

Restore preserves the source record IDs and reassigns the stored owner fields
to the active destination workspace. It refuses a destination with existing planner
data or a calendar connection. Opening a new workspace can initialize its
default settings. Opening Settings and selecting Your Data still counts as
empty. A device time zone different from UTC must match the backup. The
review checks the active owner, capacity, reminders and other preferences.
Customized settings, ownership links and existing share grants make a
workspace ineligible, even when the planning records are gone. Keep that
workspace intact and choose a new destination. Apply checks the destination
again under the same write lock used to restore the reviewed bytes. Repeating the same restore returns
its saved result. A different file requires a fresh preview.

## Large workspace backups

Choose **Prepare backup in background** in Workspace data for a large
workspace. Planner shows the number of records written and keeps the job
available after reload. Cancel stops preparation. Download uses the
normal browser file download, and Discard removes the prepared copy.
Prepared copies expire after 24 hours.

The worker streams rows from a private read-only database snapshot. It
publishes a completed file only after writing it to the private cache.
An unpublished backup is prepared again after an interrupted run or a
temporary job database error. A published backup remains downloadable
until discard or expiry. Standard JSON, CSV, and ICS
buttons remain available for direct download.

## Large workspace restores

Select the backup under **Restore workspace**. For files of 4 MiB or
larger, Planner uploads the original JSON to a private temporary file.
Choose **Cancel upload** to stop sending the file. Validation then runs in
the background and reports progress. Reload
Settings to return to the same job. Review the counts and any validation
error before choosing **Restore this backup**. Confirmation queues a
transaction that rechecks the workspace and applies the reviewed backup.
Use **Cancel restore** before the transaction commits to remove the upload.

The upload expires after 24 hours. Planner removes it after a successful
restore, validation failure, cancellation, or expiry. An interrupted
worker validates again or resumes the confirmed restore. When the workspace
write committed before the job status could be saved, the worker recovers
the result from the existing restore receipt, including after a restart.

## CLI backup and restore

The CLI uses the current Vrooli workspace access. Use the source workspace
for the backup commands and an empty destination workspace for the restore
commands. Keep each request UUID until its job is recovered.

```bash
personal-planner portability backup-start --request-key "$backup_request"
personal-planner portability backup-status --job-id "$backup_job"
personal-planner portability backup-download --job-id "$backup_job" --output ./planner-backup.json
personal-planner portability restore-start --file ./planner-backup.json --request-key "$restore_request"
personal-planner portability restore-status --job-id "$restore_job"
personal-planner portability restore-apply --job-id "$restore_job" --preview-digest "$reviewed_digest"
personal-planner portability restore-status --job-id "$restore_job"
```

Wait for `ready` before downloading. The CLI saves a completed backup with
mode 0600 and preserves any existing destination file. Wait for `previewed`
before reviewing the counts and copying the digest from the restore status.
The apply command confirms that exact preview. The job completes when its
status is `restored`.

Status commands without a job ID recover the latest job in the current
workspace. Add `--json` to a command for structured status and preview
details. `backup-cancel --job-id` cancels preparation or discards a prepared
copy. `restore-cancel --job-id` can cancel a restore before it commits.

## Formats and boundaries

- The v1 workspace JSON contains user-owned work, estimates, native calendar
  events and cancellation state, accepted allocations and applied proposal
  history, routines and occurrence changes, goals, milestone links,
  commitment revisions, manual actuals and corrections, focus history,
  reflections, wins and workspace policy. Unfinished focus sessions retain
  their last recorded accumulators and timestamps with a review-required
  state. Their elapsed interval remains uncertain and their timers cannot
  resume after restore.
- Backups carry local planning facts. Reconnect external calendar accounts
  after restore. External calendar projections, connector state, Nooch
  bindings, access grants, credentials, command receipts and generated
  forecasts/calibration are outside the v1 format. Existing native meal
  calendar entries can travel as Planner-owned entries.
- Actuals CSV contains current manual actuals and ended focus sessions,
  including recorded seconds, certainty, work links and original estimates
  when available. It leaves private notes and unfinished focus intervals in
  the native backup. Text cells that a spreadsheet may treat as formulas
  receive a literal-text prefix.
- Calendar ICS exports native uncanceled events overlapping an inclusive
  civil date range. The user can include accepted timed sessions and reveal
  titles. All-day dates retain their exclusive end, and timed items use UTC.
  A dated effort assignment has no clock interval, so it stays in the native
  backup. Calendar notes stay private. The exported file is a one-time copy.
  [iCalendar RFC 5545](https://www.rfc-editor.org/rfc/rfc5545.html)

## Direct API

These routes use the same verified Vrooli workspace context as Settings.
Responses are private and uncached. Direct downloads leave no server file.
Background jobs hold their completed attachment in the private cache until
discard or expiry.

| Method and path | Input |
| --- | --- |
| `GET /api/v1/portability/workspace.json` | Current authenticated workspace |
| `GET /api/v1/portability/actuals.csv` | Current authenticated workspace |
| `GET /api/v1/portability/calendar.ics` | `from` and `through` dates, optional `include_sessions` and `include_titles` booleans |
| `POST /api/v1/portability/restore/preview` | Unmodified backup as `application/json` |
| `POST /api/v1/portability/restore` | Same backup bytes with the preview's digest in `X-Planner-Backup-Digest` |
| `POST /api/v1/portability/exports/native` | Start preparation with a UUID in `X-Planner-Export-Key` |
| `GET /api/v1/portability/exports/native` | Latest job for the current workspace |
| `GET /api/v1/portability/exports/native/{id}` | Progress and expiry |
| `DELETE /api/v1/portability/exports/native/{id}` | Cancel preparation or discard the completed copy |
| `GET /api/v1/portability/exports/native/{id}/download` | Stream a completed attachment |
| `POST /api/v1/portability/imports/native` | Native JSON body and a UUID in `X-Planner-Import-Key` |
| `GET /api/v1/portability/imports/native` | Latest restore job for the current workspace |
| `GET /api/v1/portability/imports/native/{id}` | Progress, preview and expiry |
| `DELETE /api/v1/portability/imports/native/{id}` | Cancel validation, discard an upload, or cancel apply before commit |
| `POST /api/v1/portability/imports/native/{id}/apply` | Preview digest in `X-Planner-Backup-Digest` to queue the confirmed restore |

Native exports and restore support up to 32 MiB and 50,000 records. Calendar
export accepts up to a two-year range. An unchanged package can be retried
if the response to a confirmed restore was interrupted.

## Task archive and permanent deletion

In **Settings → Workspace data → Manage task archive**, search by task
name and choose **Archive**. Archive removes the task from active planning
and releases upcoming slots. Existing activity remains available in Review
and still informs learning. End a linked running or paused focus session
before archiving.

Choose **Undo archive** immediately or **Restore** from the archived list.
Planner restores future slots only when current availability still permits
them. If another obligation uses a released slot, undo returns a conflict
and keeps the archive intact.

Open **Review deletion** for an archived task to see the number of planning
records, manual actuals, focus sessions and milestone links affected. Choose
**Delete permanently** to remove the task and its associated history from
the live workspace. Planner regenerates learning and forecasts from the
remaining facts. It retains content-free digests to recognize previous
commands and prevent a delayed create retry from restoring deleted data.
Previously downloaded backups and installation backups follow their own
retention and can still contain earlier copies.
