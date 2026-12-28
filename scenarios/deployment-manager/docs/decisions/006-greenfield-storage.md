# ADR-006 — Domain-owned SQLite storage

Accepted. The August 2026 decision established embedded SQLite and per-domain schemas. The December revision consolidates startup and documents how existing records survive upgrades.

## Context

Early builds had overlapping schema files, unapplied migrations and repository-specific table creation. A startup warning could leave the API serving requests against missing tables. Deployment Manager now stores profiles, releases, signed publication evidence, Office settings and support history on disk. Treat an existing local database as persistent operator state.

## Decision

Each domain under `api/internal` embeds its own `schema.sql` and exposes `Schema()`. The system provider owns shared definitions in `internal/database/system.sql`. Domain tables belong in their owning packages. SQLite uses the CGO-free `modernc.org/sqlite` driver.

[The registry](../../api/internal/modules/registry.go) defines the complete set of providers. Both the API and the isolated browser server call `modules.Initialize` on a physical database before serving requests. A failed step stops startup.

1. Apply domain schemas and reconcile additive columns through API Core.
2. Inspect release and review identity indexes one table at a time. The release ledger permits distinct builds of the same commit. The review key includes the signed candidate, destination revision and authorization epoch. An older uniqueness rule prevented the same bytes from being reviewed on two servers. Each domain declares its obsolete key. A [shared transaction](../../api/internal/database/identity_migration.go) rebuilds the affected table, restores history by column name and verifies foreign keys. Unknown columns abort the change. The connection retains its original foreign key policy.
3. Apply release indexes that depend on reconciled columns. The idempotency index must be present after the first successful boot.

A domain change must preserve existing records, including data from earlier local builds. Changes that require a transformation need an explicit upgrade in the owning domain, a populated prior-state test, a rollback check and a repeat-boot check. Never delete the database as a migration step.

## Rehearse an upgrade

Run from the scenario directory. The optional installed-copy check reads a SQLite source in read-only mode, creates two disposable snapshots and upgrades only the working copy. Use private temporary storage with room for both copies. No background service, external delivery or release resumption runs in this test.

```sh
cd api
NASHIRA_UPGRADE_SOURCE="$PWD/../data/deployment-manager.db" \
  go test -count=1 -v ./internal/modules ./internal/releases ./internal/readiness
```

[The rehearsal](../../api/internal/modules/upgrade_test.go) runs initialization twice, checks database integrity, foreign keys and the release identity index, then compares the values and multiplicities of all original application rows projected onto their original columns. It reports table and row counts without printing contents. With no source configured, the suite still exercises a populated historical inbox and release ledger.

[Release migration tests](../../api/internal/releases/schema_test.go) cover preserved platform records, same-commit rebuilds, partial and expression indexes, restoration failures and foreign key enforcement. A copy rehearsal leaves the running database untouched. Verify the installed scenario separately through its normal lifecycle.
