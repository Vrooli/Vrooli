# Backup, restore, and selective reset

Three different things can look alike. Cepheus keeps them apart:

1. **Keys and sign-in.** The recovery sheet locks credentials for the credential
   authority. It restores access, never app files. The same facts stay in the
   **Keys and sign-in** section of `/rules/recovery`.
2. **Your app data.** `WorkBackupService` saves the repository contract's apps
   folder through Data Backup Manager's existing **targets, plans and runs**. It
   owns no archive format, accepts no caller path, and never reads credentials.
   Personal file recovery from a mounted backup remains
   `HeldCopyService` (see [mounted recovery](../../../data-backup-manager/docs/mounted-recovery.md)).
3. **One app's saved data.** Resetting an app stops it, moves its saved data into
   a kept copy, leaves empty places, and starts the same release again. Nothing
   is copied while the app runs. Keeping a copy is the default; deleting the live
   data and every kept copy needs a separate explicit consent and a reviewed plan.

## Saving app data now

- `GetWorkBackup` is read-only. It reports whether the backup app answers, whether
  the apps folder has any work, and the configured destinations.
- `PlanWorkBackup` is read-only. It returns one sentence, the exact destination,
  and a digest binding the app-data target, destination and manual plan. If a
  manual plan bound only to that target and destination is missing, the preview
  says a manual-only plan will be created. When a plan already exists, its
  preflight incidents are shown before a start.
- `StartWorkBackup` requires that digest and a bounded idempotency key. It
  rechecks the preview, registers the contract's apps folder as owner `vrooli`,
  name `apps` (the same target discovery suggests), creates the manual-only plan
  if needed, runs preflight again, and then asks Data Backup Manager to trigger
  the plan. The same key returns the same run; the same key with a different
  request is refused. A small `work-backup.json` receipt holds only run ids,
  check ids, destination ids and opaque digests.
- `GetWorkBackupRun` returns Data Backup Manager's own run state and each item's
  saved, failed or blocked outcome with its reason. A partial run is reported as
  partial, never collapsed into success.

The flow is local-only. It refuses another computer's target, accepts no folder or
destination path from the caller, and never writes outside Data Backup Manager.
A successful save is not proof of restore.

## Checking the saved app copy

`GetWorkBackupCheck` and `StartWorkBackupCheck` join the work backup to Data
Backup Manager's existing **recovery drill** (practice restore) and **verified
restore** records. Cepheus adds no verifier and restores nothing itself:

- `GetWorkBackupCheck` is read-only. It reports the latest successful save
  (`saved_at`), the newest successful verify restore for this target and place
  (`verified_at`, snapshot and checksum evidence), whether that proof checked the
  newest saved snapshot (`current`), any active practice check, and an honest
  `status`: `never`, `checking`, `verified`, `failed`, `interrupted`, `no_copy`,
  `stale`, `unsupported`, `unavailable` or `unknown`. Proof comes only from
  Data Backup Manager's own verify restores; a later failed or interrupted check
  never clears an earlier successful test.
- `StartWorkBackupCheck` requires the reviewed plan digest and a bounded
  idempotency key. It rechecks the work preview and identity, refuses when no copy
  or plan exists (it never creates them for a check), and starts Data Backup
  Manager's existing `RunDrill` for that plan, target and destination. A drill
  verifies the newest saved snapshot in scratch and compares it; it never restores
  over live data. The same key returns the same check, an active check is returned
  instead of started twice, and an answer about another plan, target or destination
  is refused. Receipts keep only the drill id, destination id and digest.
- The UI shows freshness, what was verified, and whether that proof is for the
  latest save. An old success stays visible as history after a failed or stopped
  check, and a stopped check says it proved neither good nor bad.
- **Limits and true restore.** A practice check restores files to a temporary
  folder and compares them; it does not put data back into apps or prove every
  app's own database/import path. Restoring lost data remains a person's action
  in Data Backup Manager's restores page (to a new/empty folder); Cepheus never
  overwrites live app data automatically. Restoring files from a mounted backup
  drive remains the independent `HeldCopyService` journey on `/computers/bring`.

## Selective reset of one app

The library plan has one `ResetApp` wish. Its owner is `internal/appinstall` +
`internal/appdata`:

- Planning reads the app's real data (`appdata.Look`), checks ownership and lock,
  and refuses without room for the retained copy. Own apps and locked core apps
  are refused; a put-away app must be brought back first.
- Applying writes the intent on record before stopping the app, then stops it,
  then uses `appdata.Clear` to keep the current data as a `WhyReset` copy and put
  empty places in place. The same release starts again. An interruption leaves
  the record so recovery restarts the release rather than leaving it stopped.
- With explicit `delete_data`, the plan warns and says it cannot be undone;
  `appdata.Delete` rechecks `MayDelete` and removes only the app's stored places
  and copies. Links out of the app's places are not followed, other volumes that
  are not connected are refused, and keys in Secrets Manager are untouched.
- Older copies stay visible under the app and can be put back after their own
  reviewed `GoBack` with `data_copy`. A removed app still keeps or restores its
  data through the existing remove-and-reinstall path.

## Limits

- Desktop packaged apps reset only their own verified account-owned app data;
  other installations, foreign publishers and legacy release folders are refused
  by the existing ownership checks.
- Backup creation uses Data Backup Manager's configured destinations and its
  existing plan/run machinery. If no destination is configured, Cepheus says so
  and links to Data Backup Manager instead of creating a local archive.
- `GetWorkBackupRun` reports Data Backup Manager's outcome; it does not certify
  application import, startup or restore completeness. Only a successful
  `GetWorkBackupCheck` proof from Data Backup Manager's verify restore counts as
  tested, and only for the snapshot it verified. A practice check never proves
  that an app can import its old data, and never replaces a person's restore of
  lost data to a new folder in Data Backup Manager.
- A mounted backup drive is an independent route: `/computers/bring` uses
  `HeldCopyService` to inspect and recover selected files from that drive. It does
  not depend on the work backup check and is never replaced by it.
