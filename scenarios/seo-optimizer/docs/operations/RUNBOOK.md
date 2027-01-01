# Operate and recover Trace

## Start / Stop / Status

Start with `vrooli scenario start seo-optimizer`, then call `vrooli scenario wait seo-optimizer` once. Use `vrooli scenario status seo-optimizer` for a snapshot. Before `vrooli scenario stop seo-optimizer`, stop active runs and reconcile uncertain owner operations.

## Common Incidents

If projects appear missing, confirm the authenticated subject and selected installation. For a conflict, load the current revision. For missing browser evidence, inspect source availability separately and reconnect Device Control.

## Backup / Restore

Use a PostgreSQL recovery point and preserve the scenario data directory, including the due-work ledger. Test restores on a disposable database, compare scope and revisions, reapply later deletion decisions and check pending owner effects before allowing writes. Project exports are for review.

## Maintenance Tasks

Inspect stale observations and unresolved receipts. Verify that expired sessions cannot dispatch new work. Recheck a saved link repair after any browser update.

## Escalation

Send migration failures and recovery decisions to the installation owner. Take unreconciled external operations to the receiving service with its operation key. Exclude tokens and private page contents from reports.

## Cross-References

[Troubleshooting](../guides/troubleshooting.md) · [Signals](OBSERVABILITY.md)
