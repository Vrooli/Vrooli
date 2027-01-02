# CLI Commands — Secrets Manager

## Source Of Truth: `cli/manifest.json`

The CLI manifest and `secrets-manager --help` are authoritative. This document is a stable orientation map.

## Global Flags

Use `--api-base`, `--instance`, `--auto-start`, and `--json` before the command when supported.

## Built-In Commands

- `secrets-manager status` shows service status.
- `secrets-manager health` checks API health.
- `secrets-manager configure` reads or updates CLI configuration.

## Scenario Commands

| Group | Operations |
|---|---|
| `credentials` | `list`, `status`, `coverage`, `validate`, `doctor`, `provision`, `delete` |
| `node-delivery` | `create`, `list`, `revoke`, `rotate` manage credential delivery to paired Vrooli Bridge nodes. These commands use the Bridge owner session. |
| `resources`, `scenarios` | inventory and metadata inspection |
| `authorization` | `show`, `set` — read or change the authorization mode (`strict` or `open`) |
| `broker` | `request-access`, `get-access-request`, `wait-access-request`, `finish-access-request --request-id <id> [--report <text>]`, `create-session`, `execute`, `revoke` use the typed credential service. Keep reports free of secrets. |
| `access` | [`ask`, `wait`, `finish`](../operations/JOBS.md), `summary`, `exit-all` for job requests, access counts and sending everyone out |
| `agents` | `list`, `name`, `stop` — the agents you have met, the one name each keeps, and the switch that ends an agent's access |
| `vault` | `status`, `unlock`, `lock`, `items --q <term> --include-trashed`, `history --id <id>`, `restore-version --id <id> --version <old> --revision <current>`, [`import-env`](../operations/ACCOUNT-MAINTENANCE.md) |
| `checkup` | `run` shows counts for duplicate accounts, reuse, password age and [local breach checks](../operations/ACCOUNT-MAINTENANCE.md#check-passwords-against-a-local-list). Add `--json` for item IDs. |

## Output Contracts

`--json` is intended for automation. Inventory and job decisions contain metadata. Treat session handles, export data and any explicitly revealed fields as sensitive.

## Authorization

`secrets-manager authorization show` reports the effective mode and where it came
from. `secrets-manager authorization set open` turns off identity verification and
grants every capability; `set strict` restores the default. A configured settings path persists changes across restarts. Strict mode requires an approver to make the change.

## Adding A New Command

Keep commands as API clients. Register the command in the CLI manifest, add a CLI test, and update this table after the route contract exists.

## Cross-References

- [API Endpoints](api-endpoints.md)
- [Configuration](configuration.md)
