# Configuration — Portal

How this scenario is configured — env vars consumed by the binaries,
the `.vrooli/service.json` manifest, and the per-user CLI config file.

The lifecycle (`vrooli scenario start`, `make start`) sets every
required variable automatically. You only need this reference when
running a binary by hand or when a scenario adds a new variable.

## Environment variables

### Required at runtime (set by the lifecycle)

| Variable | Range / format | Purpose |
|---|---|---|
| `API_PORT` | `15000-19999` | Port for the Go API server |
| `UI_PORT` | `20000-24999` | Port for the production UI server (`ui/server.js`) |

If the scenario adds WebSocket channels on the existing API or UI server, do
not add another `ports` entry. Declare an additional port only when the
scenario starts a separate listener process.

The canonical bands all sit below 32768 so Linux never hands out the
ports as outbound source ports. See the project-level
[port-allocation reference](../../../../docs/reference/port-allocation.md)
for the full policy.

### Optional overrides

| Variable | Default | Purpose |
|---|---|---|
| _(none)_ | — | The SQLite file location is **not** configurable through the environment. It is resolved from the scenario's own identity by `api-core/storage`, so no inherited variable can point one scenario at another's database. To relocate storage for a test run, set `VROOLI_STORAGE_ROOT`, which redirects the whole class tree and stays scenario-agnostic. |
| `API_TOKEN` | unset | Shared bearer token for CLI ↔ API auth (only enforce in production deployments). |
| `UI_BASE_URL` | (resolved by `@vrooli/api-base`) | External UI URL when the scenario is iframe-embedded. |

The browser UI does not read `API_PORT` directly. It resolves API calls through
the UI origin, and `ui/server.js` proxies `/api/*` plus the scenario's Connect
RPC namespace to the API process using the lifecycle-provided `API_PORT`.

### Hosted requests

For `/apps/<id>/proxy/…`, Portal checks home-device access and browser origin
before passing the original request to the shared scenario proxy. Portal's
catalog supplies the target ports. A child `/api` route goes to the child's
API when that port is available. A Connect procedure goes through the child's
UI server. Both paths carry the original upload bytes, request ID, caller
address and browser-facing host. The receiving API verifies the caller's
proof and decides what that caller may do.

If Portal advertises a custom home name, give Onboarding the same
`PORTAL_HOME_HOST` value. See [who can see the lists](../../../vrooli-onboarding/docs/internal/SECURITY.md#who-can-see-the-lists)
for the addresses that allow a home device to read without signing in.

The shared 15-second idle timeout accommodates Onboarding's 10-second
`AwaitChange` request. Streaming calls can go quiet between frames.
Portal's own `ApplicationLifecycleService/Act` has a 190-second idle
timeout. If its connection drops, refresh the application's state before
deciding whether to try the action again.

[The HTTP regression tests](../../ui/server/applicationProxy.http.test.js)
exercise the Portal entry point with local API fixtures. The shared
[host guide](../../../../packages/api-base/docs/guides/host-scenario-pattern.md)
covers route order and request framing.

### Scenario-prefixed CLI variables

`cli-core` derives a standard set of env vars from the scenario name.
For `portal` the prefix is the scenario id upper-cased with
hyphens replaced by underscores (so `my-scenario` → `MY_SCENARIO`).
The following are recognised, in precedence order (first-found wins);
substitute your scenario's prefix for `<PREFIX>`:

| Purpose | Variables |
|---|---|
| API base URL | `<PREFIX>_API_BASE`, `<PREFIX>_API_URL`, `VROOLI_API_BASE` |
| API port | `<PREFIX>_API_PORT` |
| API token | `<PREFIX>_API_TOKEN`, `VROOLI_API_TOKEN` |
| Config dir | `<PREFIX>_CONFIG_DIR`, `VROOLI_CLI_CONFIG_DIR` |
| HTTP timeout | `<PREFIX>_HTTP_TIMEOUT`, `VROOLI_HTTP_TIMEOUT` |

> **Do not** set the un-prefixed `API_PORT` for a CLI invocation —
> when CLIs run inside web-console terminals it leaks across scenarios.
> Use the scenario-prefixed form or the `--api-base` flag.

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

The template ships with `dependencies.resources: {}` — SQLite is
in-process, so no resource is required. Scenarios add resources here
when they need shared infrastructure.

## Schema bootstrap

Schema is owned per-domain. `api/internal/<dom>/schema.sql` declares
each domain's tables and is embedded into the binary via `go:embed`
from `api/internal/<dom>/schema.go::Schema()`. Cross-cutting
infrastructure (postgres extensions, custom types, cross-domain views)
lives in `api/internal/database/system.sql` — empty by default in
SQLite scenarios.

The shared registry at `api/internal/modules/registry.go::AllSchemas()`
collects them in order (system first, then domains alphabetical), and
`apidb.EnsureSchemas(ctx, db, modules.AllSchemas()...)` from
`api-core/database` applies them at startup. The path is idempotent —
all DDL uses `CREATE TABLE IF NOT EXISTS` / `ALTER TABLE … ADD COLUMN
IF NOT EXISTS`, so re-runs on every boot are no-ops.

Adding a column lands in the same diff as the Go struct field, the
repository scan, and the proto wire shape — single location, single
edit. Drops/renames in production data need the brownfield
versioned-migration helpers (`Migrate` / `MigrationProvider` in
`api-core/database`, deferred until the first scenario hits the pain).

See [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#domain-owned-schema)
for the design rationale and [`../internal/SEAMS.md`](../internal/SEAMS.md)
for the per-seam table including each domain's `<domain>.Schema` and
`database.SystemSchema`.

## CLI config file

The scenario CLI persists per-user configuration to a JSON file.
Resolution order (first match wins):

1. `${<PREFIX>_CONFIG_DIR}/config.json` (the scenario-prefixed env var; see "Scenario-prefixed CLI variables" above)
2. `${XDG_CONFIG_HOME}/vrooli/portal/config.json`
3. `~/.vrooli/config/portal/config.json`
4. `~/.config/vrooli/portal/config.json`

File shape:

```json
{
  "api_base": "http://localhost:15001/api/v1",
  "token": "optional-auth-token"
}
```

Set values via the CLI rather than editing the file directly:

```bash
portal configure api_base http://localhost:15001/api/v1
portal configure token <token>
```

## API-base resolution precedence

When the CLI calls the API, the base URL is resolved in this order
(first match wins):

1. `--api-base <url>` flag
2. Scenario-prefixed env vars (above)
3. CLI config file (`api_base` field)
4. Vrooli lifecycle port detection (`vrooli scenario port portal API_PORT`)
5. Compile-time default (only set if explicitly configured in `app.go`)

If none of these resolve, the command exits with an actionable error
("API not available — try `--auto-start` or `vrooli scenario start
portal`").

## Test/CI configuration

| File | Owns |
|---|---|
| `.vrooli/testing.json` | Test categories — lint, unit, business checks (endpoints, CLI commands), Lighthouse, bundle size |
| `.vrooli/lighthouse.json` | Lighthouse pages, thresholds, Chrome flags |
| `.vrooli/endpoints.json` | API endpoint manifest (path, method, status codes, request/response shapes, CLI mapping) |
| `.github/workflows/test.yml` | CI gate — UI lint + test, Go vet + race + coverage, E2E binary smoke |

These files are read by tooling (`vrooli scenario test`, `test-genie`,
the doc viewer) — keep them in sync with the code they describe.

### Unit testing policy profile

The `unit.policy_profile` block in `.vrooli/testing.json` declares the
template's unit-test policy. It is not a list of surfaces. Code Facts discovers
the actual `api`, `cli`, `ui`, and any additional code surfaces; Unit Health
joins those observed surfaces to the profile and reports drift.

The React/Vite template requires three roles:

| Role | Policy class | Baseline |
|---|---|---|
| `api` | `go_service` | Go `go test`, 75% total coverage, `api/internal/testutil`, production-import guardrail. |
| `cli` | `go_cli` | Go `go test`, 75% total coverage, `cli/internal/testutil`, app smoke test, production-import guardrail. |
| `ui` | `react_vite_ui` | Vitest through pnpm, jsdom setup, V8 coverage, 85% coverage thresholds, `ui/src/test-utils/renderWithProviders.tsx`. |

Scenario customizations are monotonic: they may add surfaces, add stricter
checks, or raise thresholds. They may not weaken the template baseline unless
the policy includes a waiver with an owner, reason, expiry or revisit trigger,
and the Unit Health finding evidence it addresses.

`unit.policy_profile` is the only unit-infrastructure contract emitted by this
template. Test orchestration knobs such as phase timeouts and presets stay in
their own top-level blocks; unit surfaces are discovered by Code Facts and
governed by the policy profile.

## Cross-references

- [`QUICKSTART.md`](../QUICKSTART.md) — boot the scenario in 5 minutes
- [`api-endpoints.md`](api-endpoints.md) — endpoint reference
- [`cli-commands.md`](cli-commands.md) — CLI command reference
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for env/port/lifecycle issues
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — why these surfaces exist

### Desktop session recovery

Portal retains unresolved desktop references across navigation and document reloads.
The browser stores an actor ID, realm, session references, and unresolved Open marker
under `portal.desktop-recovery.v1` in local storage. Access tokens, refresh tokens,
passwords, and screenshots are not included. Portal must persist recovery identity
before sending Open; a storage failure prevents that Open request.

After a reload, sign in with the original account in the shell recovery panel.
Historical references do not restore control. Portal reads bounded admission pages
and checks exact-session cleanup receipts. Missing or pending evidence retains the
Quit guard. A successful token refresh preserves the actor and lease; a failed
refresh requires reauthentication with the original account.

Each new Open persists a UUID and its exact request before dispatch. Checking status
reconciles that request: the owner cancels it if it has not been forwarded, or
returns its exact session for cleanup checking. It does not repeat Open or Stop.
The recovery marker uses version 2; version 1 session references remain readable.
Legacy unknown-Open markers without a request ID remain unresolved. For a forwarded request whose helper admission never occurred, the owner can sign
a permanent revocation. The helper records that revocation under its admission
lock before confirming absence. Existing leases and failed cleanup receipts remain
pending until destination cleanup succeeds; missing evidence alone is insufficient.

The native toolbar can change the activation shortcut for the current app session.
Use an accelerator such as `Control+Alt+P` or `CommandOrControl+Alt+Space`.
A refused replacement preserves the currently registered shortcut. Restart restores
the packaged default. Older companion builds expose manual presentation controls
without this setting; the browser does not register global shortcuts.

Native extension version 3 or later enables optional pre-focus desktop context capture.
`VROOLI_DESKTOP_ACTIVATION_CONFIG` names an absolute, user-owned mode-0600 JSON
file containing `socket` and the exact camelCase owner `session` reference.
The session must already be admitted to the local owner. The binding is reread on
each activation so its owner can renew it atomically. The companion supplies its native window handle. The local owner derives its
process ID from Unix peer credentials, and the helper verifies XRes ownership of
that window on the selected active, unlocked X11 desktop before and after capture. Missing, invalid, expired or unavailable configuration opens
the palette without context after at most 750ms. This path currently supports
Linux logind X11; it does not infer a desktop from the Portal API host.
The context permission does not authorize automatic session admission or input.

Version 4 adds `desktop.launch` for installed application lookup and launch from
the focused main frame. Rebuild desktop packages with the current
[extension declaration](../../desktop/native-extension.json) to use it.
Versions 1 through 3 and browser-only clients have no installed app launch bridge.
See [voice and device use](../guides/voice-and-device-use.md).
