# Stored records and recovery

Identify which records must survive a restart and which can be reconstructed.

## Storage Overview

The Vrooli storage resolver locates the Channel Manager SQLite database. The directory named by `CHANNEL_MANAGER_DATA_DIR` contains versioned policy descriptors. Saving a copy of that directory alone loses runtime work.

## Data Ownership

| Record | Identity | What it establishes |
| --- | --- | --- |
| Campaign workspace | One row per installation, monotonically increasing revision | Shared preferences, channels and pause state, plus campaign-specific posts, conversations and observations. Switching campaigns filters these records in place. |
| Account ledger | One versioned service snapshot | Platform identities, program runs, action state, observations and redacted activity events. |
| Publication | One `channel_release` row per release | Exact package and approval, placement, action, attempt and evidence with separate delivery states. Unique request keys, decisions and active placements fence competing writes. |
| Result receipt | Event kind and source reference | One observed contribution to a post’s results. Reusing the reference for conflicting facts must fail. |

## Schema Map

- [channel_manager_workspace](../../api/internal/channelmanager/workspace.go) stores revision and JSON state. A missing row reads as revision zero. The first successful insert establishes revision one.
- [channel_manager_state](../../api/internal/channelmanager/sqlite.go) stores the account service’s JSON projection. Public credential references belong here only as opaque identifiers.
- [channel_result](../../api/internal/channelmanager/results.go) stores post ID, timestamp, quantity and visit reference. The server examines tagged visit URLs at ingestion. The evidence table does not retain the full visit URL.
- [Descriptors](../../data/README.md) define policy inputs loaded at startup.

## Migrations And Compatibility

Startup creates absent tables. Preserve existing release records when adding a workspace. A workspace revision orders writes and cannot identify a schema version. Test upgrades with saved records before changing field meaning. Keep missing historical information unknown.

## Import / Export

Imported posts retain their original source. A private copy from the save error panel contains workspace state only. There is no general restore operation for that file. Use it to compare and reapply missing edits after loading the saved version. The filtered [provider release snapshot](../operations/RUNBOOK.md#pp9-release-lifecycle-projection) is also unsuitable as a database backup.

## Retention And Deletion

Retire accounts with history. Keep published references and recorded replies available for reconciliation. Back up the entire SQLite store consistently before maintenance. After restore, compare the ledger with external actions before resuming work. No automatic purge or customer erasure policy is established here.

## Privacy Notes

The private operator photo lives in browser local storage under `channel-manager.avatar`. It stays on that browser and is absent from the SQLite backup. Campaign documents may contain customer messages and unpublished content. Restrict access to downloaded copies and backups. Avoid real names in test data and use opaque result references. Never paste authentication material into posts or notes.

## Cross-References

[Backup and restore](../operations/RUNBOOK.md#backup--restore) · [Configuration](../reference/configuration.md) · [Security](../internal/SECURITY.md)
