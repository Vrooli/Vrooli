# Command-line operations

## Global flags (provided by cli-core)

Put global options before the command. Use `--api-base` for a specific installation, `--instance` for a named variant and `--no-color` in plain logs. Check command help before assuming dry-run support.

## Built-in commands (auto-provided by `cli-core`)

Use `seo-optimizer status` for API health, `seo-optimizer version` for the installed build and `seo-optimizer configure --help` for supported client settings.

## Scenario commands

Run `seo-optimizer audit https://example.org/ --json` to inspect source evidence for an authorized address. The CLI also exposes keywords, content and competitors through compatibility routes. For revisioned project work use the [project API](../workspace.md).

## Output contracts

Preserve the audit JSON with its checked URL and time. Verify browser behavior separately. Check the process exit status before consuming a result.

## Adding a new command

Register the command in cli/domains, preserve shared API resolution and test the request and error output. Never log supplied credentials.

## Cross-references

[Audit profiles](page-audit-rechecks.md) · [API operations](api-endpoints.md)
