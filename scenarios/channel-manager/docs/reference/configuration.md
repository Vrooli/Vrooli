# Configuration

## Environment variables

The [service manifest](../../.vrooli/service.json) supplies `API_PORT`, `UI_PORT` and `CHANNEL_MANAGER_DATA_DIR` through the scenario lifecycle. The data directory contains immutable policy descriptors. By default the API loads the browser consumer declaration from `.vrooli/device-control/consumer-declaration.json` beside that directory. The optional override is `CHANNEL_MANAGER_DEVICE_CONTROL_DECLARATION_PATH`.

The UI resolves API calls through `@vrooli/api-base`. The CLI has separate scenario-scoped variables. Use `--api-base` only to target a known installation. See the [CLI environment contract](../../../../packages/cli-core/README.md#scenario-cli-environment).

## Optional account and alert services

Business sign-in uses the shared installation credential store. The account authority defaults to `https://vrooli.com`. Set `LPBS_URL` only to the trusted Landing Page Business Suite issuer that owns the machine session. A test issuer needs an isolated credential store. Sign out of billing to forget the selected account in this tab. To revoke the computer’s shared session, use **Account security** on Vrooli.

**Settings → Notifications → Workspace alerts** opts in to sending generic notices on saved changes. Vrooli Events is discovered locally unless `VROOLI_EVENTS_API_BASE` is configured. Notification Hub verifies the recipient, applies urgency rules and manages devices and quiet hours. The notification publisher skips test-mode workspaces. Publication is best effort with a five-second deadline. A failed delivery leaves the workspace commit intact and records a server warning.

## Service manifest (`.vrooli/service.json`)

Single source of truth for everything the lifecycle needs to know.

| Section | Owns |
|---|---|
| `service` | name, display name, description, version, category, maintainers, repository URL |
| `ports` | port-name → env-var + range mapping (lifecycle allocates from these) |
| `cli` | command name, install scripts (per OS), invoke shape, freshness inputs |
| `lifecycle.health` | `/health` endpoint, startup grace period, periodic checks |
| `lifecycle.setup` | build steps + idempotency conditions (binary present, UI bundle fresh) |
| `lifecycle.develop` | how to start the running scenario |
| `lifecycle.stop` | how to shut down cleanly |
| `environment` | static env vars set for every lifecycle step |
| `dependencies.resources` | shared local resources (postgres, redis, qdrant, …) |

## Schema bootstrap

The [API registry](../../api/internal/modules/registry.go) supplies the SQLite schema at startup. The storage resolver selects the database independently of the descriptors. See [records and compatibility](../concepts/DATA.md).

## CLI config file

CLI Core resolves the configuration directory using `CHANNEL_MANAGER_CONFIG_DIR` and its shared defaults. Prefer lifecycle discovery. A stored `api_base` can point the CLI at a different installation. Check the selected destination before writing. Keep credentials out of command history.

## API-base resolution precedence

For network clients, check the explicit `--api-base` flag, `CHANNEL_MANAGER_API_BASE` or `CHANNEL_MANAGER_API_URL`, the saved API base and lifecycle discovery. The [CLI entry point](../../cli/app.go) selects the owner socket by default for local human sessions where available and disables port discovery in that mode. Agent contexts retain their own scoped access over the network.

## Test/CI configuration

The [test policy](../../.vrooli/testing.json) governs lint, unit and suite checks. The [endpoint manifest](../../.vrooli/endpoints.json) describes registered service operations. Use the [verification matrix](../internal/TESTING.md) to determine what a passing phase establishes.

## Cross-references

[Quickstart](../QUICKSTART.md) · [API](api-endpoints.md) · [CLI](cli-commands.md)
