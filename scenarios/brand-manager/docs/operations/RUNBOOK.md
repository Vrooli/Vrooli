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

Check `GET /api/v1/workspace` for saved brands and import totals. Brands discovered only in the repository appear in the catalog until the first edit. The original archive yielded 12 brands, 140 candidates, 48 versions and 756 files totaling 144,395,829 bytes. The following rehearsal works in a temporary directory and compares candidate bytes against the archived studies.

```bash
cd api
BRAND_MANAGER_REHEARSAL_ROOT="$(git rev-parse --show-toplevel)" go test -count=1 -v ./internal/workspace
```

A checksum mismatch stops the import. Preserve both copies and compare the named file with the archive. Startup retries a partial import and checks files already present.

## Backup / Restore

The Storage settings can create manual backups or schedule nightly copies. Managed ZIP archives include `snapshot.db`, editor documents and assets. When enabled, the scheduler checks every 15 minutes and creates a nightly copy after 02:10 local time. A configured retention window applies to nightly copies. Approved history survives archived draft cleanup.

Use the storage controls to queue a move or restore. Inspect the pending destination before restarting the scenario. An unavailable selected volume stops startup. Keep the default namespace and its `library-control` directory available even when the active library lives elsewhere.

For a complete offline copy including any external assets, use this procedure.

1. Stop the scenario with `make stop`. Copy the entire managed directory, including SQLite sidecars and any external assets directory, to a private backup. Verify the copy before moving the original. Keep the database with the folders because asset identifiers and Connect generation history depend on its tables.
2. For recovery, preserve the damaged directory separately. Restore the complete backup into the same namespace and restore external assets at their original path. Run `make start` and `vrooli scenario wait brand-manager`.
3. Inspect the library, open an approved version and verify that original candidate images load. A missing Connect brand lookup row is recreated from its folder on startup. An archived brand keeps its versions and can be restored through a full document PUT.

## Common Incidents

### Save failures

HTTP 412 means that a conditional write lost a race or the requested identifier is in use. Preserve a local copy and merge into a fresh read. A version conflict can mean the submitted approval number is stale or skips a version. An approval may also require a fresh second review. Fetch the current document before merging changes. If saving fails, preserve the open editor and check disk space, directory permissions and the API log before retrying. A request over 64 MiB exceeds the per-document limit.

## Escalation

Preserve the failing request path, HTTP status, scenario logs and affected version. Keep unpublished artwork and tokens out of issue reports. Record repeatable defects in [Problems](../internal/PROBLEMS.md).

## Cross-References

[Storage](../concepts/DATA.md) · [Testing](../internal/TESTING.md) · [Configuration](../reference/configuration.md)
