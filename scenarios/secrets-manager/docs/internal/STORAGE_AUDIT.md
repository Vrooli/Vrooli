# Secrets Manager storage audit

## Storage roles

| Runtime | Metadata store | Secret-value authority |
| --- | --- | --- |
| Managed shared service | Lifecycle-provisioned PostgreSQL metadata | Credential authority (host key service or encrypted authority store) |
| Tier 2 desktop bundle | Private SQLite metadata under `APP_DATA_DIR` | Desktop secret service or explicit operator input |

The private and managed databases both contain encrypted vault items, history and pending password changes. Store the original vault encryption key separately. The external credential authority retains project secrets. A snapshot must cover the entire database, including `pm_password_rotations` and `pm_key_limits`.

## Desktop storage contract

The API resolves the database with `api-core/storage` using
`ProfileDesktop`, `APP_DATA_DIR` as the controlled root, and the
variant-aware scenario namespace. The resulting database path is:

`APP_DATA_DIR/data/vrooli/<namespace>/secrets-manager.sqlite`

The API creates the data directory with mode `0700` and restricts the database
file to mode `0600`. The resolver keeps live and shadow variants separate.

## State preservation

The desktop bootstrap migrates the former
`APP_DATA_DIR/runtime/api/secrets-manager.sqlite` location only when the
resolver-owned destination does not exist. It checkpoints SQLite WAL state
before moving the database. An existing destination is authoritative and is
not overwritten.

## Restored state

`TestRecoveredRotationDoesNotResubmitSiteChange` creates an isolated SQLite snapshot with `VACUUM INTO`, checks every vault table and the saved reservation, then activates recovery. Activation exhausts the current UTC day's priced-key budget. The pending candidate must pass a fresh sign-in before commit. See [account maintenance](../operations/ACCOUNT-MAINTENANCE.md) for the adapter contract. This test covers the application restore path. Data Backup Manager owns deployment-specific snapshot and drill evidence.

## Validation

- `go test . -run '^TestDesktopDatabase' -count=1` validates metadata access,
  file permissions, and legacy-state migration.
- `storage-manager validate scenario secrets-manager` passes. The API now opens
  a `*database.RoutedDB`, applies its PostgreSQL schema through
  `database.EnsureSchemas`, mounts `apihttp.TestModeMiddleware`, and registers
  `devrouting.Register`. Test Genie can install a per-run test pool without
  restarting the scenario or risking the primary database.
- Advisories flag direct filesystem writes and SQL in files that also contain HTTP handlers. Use the validator output for current locations.

## Managed-service boundary

When credential-authority status is unavailable, the Secrets Manager API returns
an unavailable response. It does not scan local files or environment variables
for a fallback result. Provisioning writes only through the credential-authority
client and accepts values from the guarded stdin path.
