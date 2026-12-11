# Storage Module (`api-core/storage`)

## Purpose

`api-core/storage` provides a single, testable seam for runtime storage path policy and safe file operations.

It avoids leaking OS-specific path decisions into scenario code and keeps mutable data out of source trees.

SQLite connections use `SQLiteDSN` for scenario-owned paths or `SQLiteDSNAt` for
an explicit test/diagnostic path. Configure pragmas through `SQLiteTuning` rather
than appending DSN text. `JournalSizeLimitBytes` sets a positive retained journal
or WAL limit after a reset; zero preserves the existing SQLite default. This
does not bound the WAL while readers prevent a checkpoint.

Use `SQLiteLiveReadOnlyDSNAt` for a read-only connection that must see a live
writer's committed WAL data. It creates no files and participates in SQLite
locking. `SQLiteReadOnlyDSNAt` is for external inspection: it uses immutable
mode for a quiescent database and normal locking when a WAL is present.

## SQLite file maintenance

Declare the main file and both SQLite sidecars in the scenario's storage entries.
The main file declares `sqlite_maintenance` once. Use `reuse` with a byte budget
for workloads that benefit from keeping unused pages, `incremental` for
routinely pruned data, or `external` for upstream-managed or read-only files.
Keep WAL and shared-memory files under SQLite's control.

An incremental owner calls `retention/sqlitemaintenance.Initialize` before
creating tables, then calls `Maintain` from its retention loop. Row retention stays
with the owning domain. Measure main-file bytes and WAL bytes and distinguish
a busy checkpoint from completed filesystem reclamation.

Existing files need an owner-controlled migration to enable incremental mode.
Before a rewrite, prove that callers can preserve durable row identity, secure
a restorable backup, check scratch capacity, and drain competing work. A live
retention tick uses bounded incremental maintenance and can defer a blocked
checkpoint. It must not assume authority to rewrite an existing database.

## Architecture Boundaries

1. `Resolver`
- Responsibility: resolve absolute storage directories by class and scenario.
- Non-responsibility: IO migration, retention, backup policies.

2. Filesystem helpers
- Responsibility: create storage directories and perform atomic file writes.
- Non-responsibility: domain serialization and schema evolution.

3. Error model
- Responsibility: classify caller-facing storage failures.

## Brownfield SQL migrations

Real-user schema evolution belongs to the owning domain under
`internal/<domain>/migrations/`. Embed timestamped SQL files and implement
`database.MigrationProvider` with a stable domain ID and the embedded
filesystem. Migration files contain one `-- +goose Up` section and no Down
section; recovery uses the owner-approved recovery point, not reverse SQL.

`database.DescribeMigrations` returns a digest over the ordered migration file
names and bytes plus the required version. It also exposes each version's file
digest. Bind that identity to the exact candidate. `database.ObserveMigrations`
reads the domain's version and content-lineage tables without creating them and
returns the applied and pending versions. Every applied version must match the
candidate's exact file digest; changing a historical migration while adding a
new one is unknown and fails closed. The version row and content digest are
written in the same Goose transaction, so a migration cannot commit without
its identity. Migrations that disable transactions are rejected. A missing
history table, missing version-zero baseline, missing content lineage for an
applied migration, out-of-set version, or non-prefix history is unknown and
fails closed. Do not infer a baseline or stamp an existing database during
service startup.

`database.ApplyMigrations` checks the reviewed migration-set digest and
predecessor version again before applying forward migrations. Callers must
serialize this operation behind the target's release fence, bind its inputs to
the reviewed candidate and recovery point, and verify the resulting version
before declaring activation complete. `EnsureSchemas` remains the declarative
greenfield path; it is not brownfield migration evidence.

This substrate currently has no baseline-adoption operation. A production
database with an unknown schema therefore remains ineligible for migration
apply until an owner-reviewed observation and baseline workflow exists.

## Storage Classes

1. `config`
- Durable configuration (small files, user/admin controlled).

2. `data`
- Primary mutable application data.

3. `cache`
- Rebuildable artifacts (safe to evict).

4. `logs`
- Operational logs and diagnostics.

5. `state`
- Runtime state/checkpoints/lockfiles.

## Profiles

1. `auto`
- Default; resolves user-scoped paths under the **operator runtime home** (`~/.vrooli`).

2. `desktop`
- Explicit desktop behavior (currently same policy as `auto`).

3. `mobile`
- Reserved profile for future mobile adapters (currently same policy as `auto`).

4. `vps`
- Server-style roots (`/etc`, `/var/lib`, `/var/cache`, `/var/log`, `/var/lib/vrooli-state`).

### User-profile default = the operator runtime home (`~/.vrooli`)

For the user-scoped profiles (`auto`/`desktop`/`mobile`), the five class roots resolve
under the operator runtime home via the `repo-contract-go` `runtime_home` authority
(`RuntimeHomeEntryPath`), **not** XDG/`os.UserConfigDir`/macOS `Library`/Windows `AppData`:

| Class | Default root |
|---|---|
| `config` | `~/.vrooli/config` |
| `data` | `~/.vrooli/data` |
| `cache` | `~/.vrooli/cache` |
| `logs` | `~/.vrooli/logs` |
| `state` | `~/.vrooli/state` |

Each is then class-scoped to `<root>/<app>/<scenario>` (e.g. `~/.vrooli/data/vrooli/<scenario>`).

This default is **OS-agnostic** — the runtime home is operator-home-shaped, so there is no
per-OS branching. `~/.vrooli` is the single machine-readable storage authority
(`.vrooli/repo-contract.json` `runtime_home`); see `docs/repo-contract.md` §"Operator Runtime Home".

**No fallback.** If the runtime-home contract cannot be loaded, resolution returns an error
rather than silently producing an XDG path. The sanctioned escape for a genuinely standalone
consumer outside a Vrooli checkout is the env/per-call overrides below — never an XDG fallback.

`home` is supplied via the `UserHomeDir` seam (defaults to `os.UserHomeDir`); composition roots
that may run under sudo should inject a sudo-aware resolver so data lands under the invoking
user's home, not `/root`.

## Overrides

### Global Root Override
- `VROOLI_STORAGE_ROOT`
- Maps all classes under `<root>/{config,data,cache,logs,state}`.

### Class-Specific Overrides
- `VROOLI_CONFIG_ROOT`
- `VROOLI_DATA_ROOT`
- `VROOLI_CACHE_ROOT`
- `VROOLI_LOGS_ROOT`
- `VROOLI_STATE_ROOT`

### Per-call Override
- `Options.RootOverride` (must be absolute)

## Safety Guarantees

1. Scenario ID validation
- Rejects empty/invalid IDs.
- Restricts to alnum, `-`, `_`, `.`.

2. Path traversal protection
- `Resolver.Path(...)` rejects absolute rel paths.
- Rejects `..` escapes from class root.

3. Atomic writes
- `WriteFileAtomic` writes to temp file in target dir, fsyncs, chmods, then renames.

## Testing Seams

`ResolverConfig` supports deterministic seams for:
- env reads (`EnvGet`)
- the operator home from which `~/.vrooli` is derived (`UserHomeDir`)

This allows policy testing without mutating process-global env. The `RuntimeOS`,
`UserConfigDir`, and `UserCacheDir` fields are retained accepted seams for API
compatibility but no longer influence the user-profile default (which is the
OS-agnostic runtime home). Tests that need a hermetic root should set
`VROOLI_STORAGE_ROOT` / per-class `VROOLI_*_ROOT` / `Options.RootOverride`, or pin
`HOME` to a temp dir.

## Usage Pattern

1. Build resolver once at startup.
2. Resolve/ensure class directories for active scenario.
3. Use `Resolver.Path` + `WriteFileAtomic` for persisted files.

## Future Extensions

1. Mobile-native adapters for sandboxed path providers.
2. Optional advisory locks in `state` class.
3. Retention/rotation helpers for logs/cache (separate package to preserve boundary clarity).
