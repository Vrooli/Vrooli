# Project storage and access

SEO Optimizer runs a private, single-owner workspace per authenticated subject. The trusted computer gets its own local workspace when no identity lock or desktop session is configured. A configured desktop session requires proof even on loopback. Remote requests require verified owner sign-in through API Core and the SEO Optimizer write capability for Access bindings. A forwarded host, browser origin, explicit invalid credential or claimed agent identity cannot establish ownership. A website address never establishes Search Console authority. The trusted computer identity cannot provide human approval.

## Data boundaries

The forward migrations in `api/internal/workspace/migrations` run beside the previous compatibility schema. The first migration creates separate accounts, projects, properties, record revisions and activity. The second adds scoped reviews and execution receipts. The retention migration assigns an installation identifier and adds an owner-only erasure ledger. Version history, lineage digests and row policies are verified at startup. Before changing an applied migration, create a new version and review the predecessor and digest in `migration.go`. A missing policy, unknown predecessor or changed digest needs operator intervention. Do not rewrite prior SQL.

Legacy website rows are globally unique by URL. The migration makes no ownership guesses. It leaves measurements, archives, timers, demand data and the due-work ledger with their existing owners. To roll back the API, stop new writes, reconcile running or uncertain work, preserve a database backup, then restore the previous application. Preserve the new tables for recovery. No new project writes mirror to the legacy schema.

Each transaction resolves its owner, sets tenant and project scope, checks project availability, and locks the project before changes. Foreign keys include both IDs. Source URLs are retained when the primary address changes. A changed goal, address or restore invalidates earlier evidence by advancing `scopeChangedAt`. A display-name edit leaves it alone. JSON records carry a schema version and immutable revisions. Removing a record appends a tombstone. Update conflicts return HTTP 409 and require a reread. Only dedicated handlers write capture, settings and measurement receipts.

## Local HTTP interface

All routes use the scenario API base. Send one JSON object per write.

- `GET /api/v1/projects` returns active and deleted projects. `POST` accepts `name`, `url`, `goal` and `scenario`. A concept can begin without a URL.
- `GET /api/v1/projects/{id}` returns the project and current records. `PATCH` accepts `revision` and changed name, goal or URL.
- `PUT /api/v1/projects/{id}/records/{kind}/{key}` takes `revision` and an object named `data`, up to 4 MiB. Use revision zero for creation. `DELETE` takes the current revision. Names accept letters, digits, dots, underscores or hyphens (maximum length 100).
- `GET /api/v1/projects/{id}/activity` returns recent changes (limit 100). `GET /api/v1/projects/{id}/export` downloads the current project, its properties, record history, local execution receipts and activity. Keep exports private. External services manage their own files and audit logs.
- Export before deletion. `DELETE /api/v1/projects/{id}` takes the current revision. Stop active work first. Deletion revokes project permissions, clears a matching preferred project, and blocks reads and effects. `POST /api/v1/projects/{id}/restore` takes the deleted revision within seven days. The database clock determines the deadline. Expired rows disappear from the recovery list. Review access again after recovery. Deleted data stays in the database pending a separately authorized purge. Recovery expiry does not erase backups or external assets.

## Verification and hosting limits

From `api`, run `go test ./internal/workspace`. To include database isolation and migration replay, set `SEO_TEST_ADMIN_DSN` and `SEO_TEST_CLIENT_DSN` to lib/pq keyword DSNs for a disposable PostgreSQL database. Use a non-owner login without superuser or bypass privileges for the client. The test creates and removes a temporary schema, applies both schema generations twice, exercises competing writers, checks sibling isolation, and verifies that a missing row policy blocks startup.

This is a private installation. The application uses its existing database connection at startup. Shared hosting still requires separate migration and runtime credentials, verification of row policies under the deployed role, a retention and backup removal policy, and an independent purge authority.

## Restricted runtime rehearsal

The [retention test](../api/internal/workspace/retention_test.go) upgrades a database with existing private records, checks the migration identity and runs project operations as a second login. Its schema is disposable. Run it with both test DSNs set from the API directory using `go test -race -count=1 ./internal/workspace -run TestRetentionAuthorityAndBackupReplay`.

For a proposed deployment, have the database owner apply migrations separately. The runtime role needs schema usage, sequence usage for activity, select and insert on the workspace and execution tables, and updates on workspaces, projects, properties and batches. Exclude installation identity, migration history, maintenance functions and erasure receipts. Avoid broad grants on future tables. Run `workspace.VerifyRuntime(ctx, pool)` against the actual runtime pool before considering deployment. It refuses privileged memberships, table ownership, schema creation, direct project deletion, changes to prior receipts and maintenance privileges. It checks database permissions only. Local mode performs migrations on its own connection. For separate roles, run the built API binary with the migrate-workspace argument under the migration owner. Grant the runtime read access to schema_migrations_seo_workspace and schema_migration_lineage_seo_workspace. Start the service with SEO_DATABASE_MODE=restricted under the application login and a configured identity provider. This mode checks the schema without applying migrations and disables trusted-device fallback, unscoped compatibility routes and desktop Google collection. Verify the target installation separately before admitting users. A passing rehearsal cannot qualify that configuration for shared hosting.

## Expiry and permanent erasure

The [retention migration](../api/internal/workspace/migrations/20261231000300_retention.sql) installs an offline database operation. There is no HTTP or scheduled purge. Permanent erasure requires its own approval from the data owner. Keep applications and workers stopped during maintenance. Reconcile uncertain effects, confirm backup retention and collect the current installation, workspace, project, subject and deletion revision from the authorized installation. Keep all identifiers private.

The migration owner invokes `seo_purge_expired` with bound parameters in a transaction on the trusted schema. Supply arguments in this order.

| Argument | Meaning |
|---|---|
| expected_installation | UUID in seo_installation from the approved deployment |
| expected_workspace, expected_project | Exact workspace and project UUIDs |
| expected_revision | Project revision at deletion |
| owner_subject | Account binding recorded on the workspace |
| backup_expiry | Expected end of backup retention in UTC. Null indicates unresolved expiry. |
| pending_owners | Array of external service names still needing follow-up. An empty array requires prior reconciliation. |
| replay | False for the original authorized operation. True only during a verified backup recovery. |

The operation rejects an active project, an open recovery window, a changed revision, an owner mismatch or outstanding work. It records a minimal receipt and removes the project and dependent properties, history, activity, reviews, batches and events within the same transaction. True means the row was removed. False means the exact removal already happened. Preserve the committed receipt independently of application backups. Track backup expiry and every outstanding service separately. The operation removes database rows only. It cannot erase external drafts, downloaded exports, PostgreSQL backups or remote artifacts.

## Reapply erasures after database recovery

Keep the restored installation offline. Verify the installation UUID against the independent backup inventory. Import only previously committed, authenticated erasure receipts for that installation into seo_erasure_receipts. Treat absent, conflicting or untrusted evidence as a recovery blocker. An independently initialized database has its own UUID. Never change it to force a match. A cloned backup carries the source UUID and must remain isolated from independent installations.

For each receipt use the original scope, owner and deletion revision with replay enabled. The routine can reject newer project state or outstanding work. Resolve those conflicts offline with the relevant owner. A receipt authorizes removal of an older snapshot even if that snapshot predates the original soft deletion. Verify the scoped payload is gone and neighboring projects remain available. Restore still-pending soft deletions and revoked access separately from the latest trusted activity records before reconnecting. Receipt safekeeping, independent backup expiry verification, pending deletion reconciliation and downstream removals remain operational responsibilities.
