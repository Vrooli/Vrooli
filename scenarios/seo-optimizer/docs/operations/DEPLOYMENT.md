# Private installation and release gates

## Supported Tiers

The qualified target is a trusted private installation. A remote owner session needs verified authentication. Shared hosting and paid operations have additional gates.

## Runtime Requirements

Use the scenario lifecycle to resolve PostgreSQL, build the API and stage the browser modules. Device Control and Chromium are needed for their respective browser checks.

## Packaging

The Go binary embeds the workspace SQL. The UI build copies runtime modules and the iframe bridge to dist. Keep private evidence, data and secrets outside served files.

## Release Checklist

Back up PostgreSQL and owned ledger files. Run unit and documentation checks. Verify forwarded access denial, project isolation, recovery and browser behavior. Before approving a public target, require independent [public page evidence](../public-page-checks.md).

## Rollback

Stop new work and reconcile owner requests before restoring the previous application. Preserve forward migration history and every new receipt. Restore data only through the database owner after auditing deletions made since the backup.

## Cross-References

[Runbook](RUNBOOK.md) · [Configuration](../reference/configuration.md)
