# Brand Manager runbook

Start the managed API, verify imported identities and recover a workspace after a failed save or storage change.

## Start / Stop / Status

Run `make start` from the scenario directory, then `vrooli scenario wait brand-manager`. Use `make logs` for startup errors and `make status` for a snapshot. The first start may take longer because it copies and verifies archived logo studies.

Run `make stop` to shut down the scenario before an offline backup.

### Managed storage

The storage resolver selects a separate data directory for each variant. The normal local directory is `~/.vrooli/data/vrooli/brand-manager/`.

| Path | Contents |
|---|---|
| `brands/<id>/brand.json` | Complete editor document, including place links, draft and approval number |
| `brands/<id>/versions/<n>/brand.json` | Immutable approval. Restore it as a new draft to preserve later approvals. |
| `brands/<id>/work/` | Current model and layers projected from the editor document |
| `brands/<id>/directions/` | Candidates and original imported identity |
| `brands/<id>/places.json` | Linked scenario names |
| `index.db` | SQLite tables for existing Connect clients, generation and asset lookup |
| `assets/` | Original images. A configured `ASSETS_PATH` overrides this location. |
| `settings.json` | Workspace preferences, families and activity |
| `studies.json`, `studies/` | Import totals, archived source files and SHA-256 checksums |

The normal instance copies the previous scenario-local database into `index.db` using SQLite's online snapshot operation on first start. A completed import leaves both original databases untouched. The old database beside the assets was empty on the source installation. Existing variants keep their own namespaces. The import reads the repository root from `VROOLI_ROOT`.

## Maintenance Tasks

### Verify a migration

If a brand folder contains `pending.json` after an interrupted save, preserve the entire folder, including its version directories. Startup verifies the pending identity and approval number. For writes carrying a base revision, it also checks the starting and intended documents. If a newer draft blocks recovery, keep both copies and compare them before restoring a consistent backup. Deleting the pending file can lose a write that already reached the version directory.

Check `GET /api/v1/workspace` for saved brands and import totals. Brands discovered only in the repository appear in the catalog until the first edit. The original archive yielded 12 brands, 140 candidates, 48 versions and 756 files totaling 144,395,829 bytes. The following rehearsal works in a temporary directory and compares candidate bytes against the archived studies.

```bash
cd api
BRAND_MANAGER_REHEARSAL_ROOT="$(git rev-parse --show-toplevel)" go test -count=1 -v ./internal/workspace
```

A checksum mismatch stops the import. Preserve both copies and compare the named file with the archive. Startup retries a partial import and checks files already present.

## Backup / Restore

### Create a verified backup

Use **Settings → Library and storage** to save a manual copy or enable nightly backups. Brand Manager checks every 15 minutes for a nightly copy after 02:10 server time. The ZIP contains an online SQLite snapshot, editor documents, studies and assets. Allow space for both the ZIP and an expanded copy. Before publishing it, Brand Manager extracts the archive, validates records and resolves indexed assets in temporary storage. Only a verified nightly copy permits expiration of old nightly copies and archived drafts. Manual copies and approved versions survive retention.

### Move or restore a library

Choose a new folder outside both the active library and its default namespace for a move. For a restore, choose a saved backup or upload a trusted ZIP up to 2 GiB. Restore replaces settings, including agent preferences. The installation keeps its current spending and review receipts. A configured `ASSETS_PATH` requires offline migration.

Check the pending operation in Settings before restarting. If a request times out, refresh the panel and check the saved copies and pending destination before trying again. After restarting, confirm the active folder and open a version with an original asset. The previous library remains on disk. Keep the default namespace and its `library-control` directory available even when the active library lives elsewhere.

### Recover an interrupted change

- If the previous library remains active, preserve both folders and check `make logs`. Cancel a failed request in Settings before scheduling a fresh operation. Cancellation removes staged data. It leaves the active library and any existing destination intact.
- If the destination is already active, check permissions on `library-control`. On startup Brand Manager retires the completed request without copying the library again.
- If the pending record is unreadable, saved backups remain visible. Stop the scenario, preserve the control folder and both libraries, and inspect `pending.json` alongside `active.json`. Recover those records from a consistent offline copy before restarting. If the active volume is unavailable, reconnect it at the configured location.

### Offline backup and recovery

For a complete offline copy including any external assets, use this procedure.

1. Stop the scenario with `make stop`. Copy the default namespace, the active library if it lives elsewhere, SQLite sidecars and any external assets directory to a private backup. Verify the copy before moving the original. Keep the database with the folders because asset identifiers and Connect generation history depend on its tables.
2. For recovery, preserve the damaged directory separately. Restore the default namespace, active library and external assets at their original paths. Run `make start` and `vrooli scenario wait brand-manager`.
3. Inspect the library, open an approved version and verify that original candidate images load. A missing Connect brand lookup row is recreated from its folder on startup. An archived brand keeps its versions and can be restored through a full document PUT.

## Common Incidents

### Save failures

HTTP 412 means that a conditional write lost a race or the requested identifier is in use. Preserve a local copy and merge into a fresh read. A version conflict can mean the submitted approval number is stale or skips a version. An approval may also require a fresh second review. Fetch the current document before merging changes. If saving fails, preserve the open editor and check disk space, directory permissions and the API log before retrying. A request over 64 MiB exceeds the per-document limit.

## Escalation

Preserve the failing request path, HTTP status, scenario logs and affected version. Keep unpublished artwork and tokens out of issue reports. Record repeatable defects in [Problems](../internal/PROBLEMS.md).

## Cross-References

[Storage](../concepts/DATA.md) · [Testing](../internal/TESTING.md) · [Configuration](../reference/configuration.md)
