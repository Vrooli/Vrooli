# Configuration — Performance Health

How this scenario is configured — env vars consumed by the binaries,
the `.vrooli/service.json` manifest, and the per-user CLI config file.

The lifecycle (`vrooli scenario start`, `make start`) sets every
required variable automatically. You only need this reference when
running a binary by hand or when a scenario adds a new variable.

## Environment variables

### Required at runtime (set by the lifecycle)

See the [canonical port allocation reference](../../../../docs/reference/port-allocation.md) for API and UI ranges and the full listener policy.

If the scenario adds WebSocket channels on the existing API or UI server, do
not add another `ports` entry. Declare an additional port only when the
scenario starts a separate listener process.



### Optional overrides

| Variable | Default | Purpose |
|---|---|---|
| _(none)_ | — | The SQLite file location is **not** configurable through the environment. It is resolved from the scenario's own identity by `api-core/storage`, so no inherited variable can point one scenario at another's database. To relocate storage for a test run, set `VROOLI_STORAGE_ROOT`, which redirects the whole class tree and stays scenario-agnostic. |
| `API_TOKEN` | unset | Shared bearer token for CLI ↔ API auth (only enforce in production deployments). |
| `UI_BASE_URL` | (resolved by `@vrooli/api-base`) | External UI URL when the scenario is iframe-embedded. |

The browser UI does not read `API_PORT` directly. It resolves API calls through
the UI origin, and `ui/server.js` proxies `/api/*` plus the scenario's Connect
RPC namespace to the API process using the lifecycle-provided `API_PORT`.

### Scenario-prefixed CLI variables

`cli-core` derives a standard set of env vars from the scenario name.
For `performance-health` the prefix is the scenario id upper-cased with
hyphens replaced by underscores (so `my-scenario` → `MY_SCENARIO`).
The following are recognised, in precedence order (first-found wins);
substitute your scenario's prefix for `<PREFIX>`:

The standard variable names and order come from `cliapp.StandardScenarioEnv`; see the [CLI Core scenario environment contract](../../../../packages/cli-core/README.md#scenario-cli-environment). Keep scenario-specific additions in this reference.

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
2. `${XDG_CONFIG_HOME}/vrooli/performance-health/config.json`
3. `~/.vrooli/config/performance-health/config.json`
4. `~/.config/vrooli/performance-health/config.json`

File shape:

```json
{
  "api_base": "http://localhost:15001/api/v1",
  "token": "optional-auth-token"
}
```

Set values via the CLI rather than editing the file directly:

```bash
performance-health configure api_base http://localhost:15001/api/v1
performance-health configure token <token>
```

## API-base resolution precedence

When the CLI calls the API, the base URL is resolved in this order
(first match wins):

1. `--api-base <url>` flag
2. Scenario-prefixed env vars (above)
3. CLI config file (`api_base` field)
4. Vrooli lifecycle port detection (`vrooli scenario port performance-health API_PORT`)
5. Compile-time default (only set if explicitly configured in `app.go`)

If none of these resolve, the command exits with an actionable error
("API not available — try `--auto-start` or `vrooli scenario start
performance-health`").

## Test/CI configuration

| File | Owns |
|---|---|
| `.vrooli/testing.json` | Test categories — lint, unit, business checks (endpoints, CLI commands), Lighthouse, bundle size |
| `.vrooli/lighthouse.json` | Lighthouse pages, thresholds, Chrome flags |
| `.vrooli/endpoints.json` | API endpoint manifest (path, method, status codes, request/response shapes, CLI mapping) |
| `.github/workflows/test.yml` | CI gate — UI lint + test, Go vet + race + coverage, E2E binary smoke |

These files are read by tooling (`vrooli scenario test`, `test-genie`,
the doc viewer) — keep them in sync with the code they describe.

## Cross-references

- [`QUICKSTART.md`](../QUICKSTART.md) — boot the scenario in 5 minutes
- [`api-endpoints.md`](api-endpoints.md) — endpoint reference
- [`cli-commands.md`](cli-commands.md) — CLI command reference
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for env/port/lifecycle issues
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — why these surfaces exist


### Lighthouse device settings

The native runner reads each page's `viewport` (`desktop` or `mobile`) before
`global_options.lighthouse.settings.formFactor`. Desktop uses Lighthouse's own
`--preset=desktop`, including its screen, user agent and throttling defaults.
Global `screenEmulation` and `throttling` fields override that preset; a page
switching device gets that device's defaults instead of the global device's
screen/throttle overrides. The runner also forwards `onlyCategories`,
`skipAudits`, `throttlingMethod` and `timeout_ms`.
It rejects unknown device/throttling values and refuses to score a report whose
recorded `configSettings.formFactor` differs from the declared device. Thresholds
are unchanged. This fixes report `knw-1792123967704779496`.

### Lighthouse browser isolation

Install Lighthouse for the service user, or provision the local npm cache
against the same Node version used by the service. The runner probes a
cached CLI with `npx --offline --no -- lighthouse --version` and never
downloads it for an audit. Use an installed Chrome or an absolute
`CHROME_PATH` supplied by the host.

`global_options.chrome_flags` supports `--headless`, `--headless=new`,
`--disable-gpu`, `--disable-dev-shm-usage`, `--disable-background-networking`
and `--disable-quic`. Existing `--no-sandbox` requests are ignored.
Other flags are rejected. Scenarios cannot choose a profile, turn off
browser isolation or attach to an existing desktop session.

On Linux, [chrome-launcher](https://github.com/GoogleChrome/chrome-launcher/blob/main/src/chrome-launcher.ts)
adds `--disable-setuid-sandbox` by default. The runner removes that switch
and launches Chrome with a temporary home and minimal environment. The
[helper check](../../../../packages/platform-go/chromesandbox/helper_linux.go)
accepts only a system-installed, root-owned
[Chrome sandbox helper](https://github.com/chromium/chromium/blob/main/docs/linux/suid_sandbox_development.md)
under trusted directories. An inherited helper override is discarded.
Chrome can also use its native namespace sandbox on supported hosts.
If neither mechanism works, the audit is unavailable. Run audits on an
appropriate unprivileged host and keep system policy intact.

### Measure one reviewed page

Use the generated `LighthouseService.RunLighthouse` client on the Performance
Health owner's private socket. Pass `localhttp.BaseURL` and
`localhttp.NewTransport(localhttp.ScenarioNamespace("performance-health"), false)`.
A TCP call, even to localhost, cannot launch this mode. A caller in a variant
requires its corresponding Performance Health owner. If it is unavailable,
leave the measurement unavailable.

Set `scenario` to the exact running target, including its variant when present.
Supply a canonical `routePath` such as `/` or `/runs` and `coldLoads` of 1 or 3.
Omit `path`. The selected route must appear exactly once in the scenario's
enabled Lighthouse config. Queries, fragments, directory overrides, ambiguous
viewports and automatic routing to a different instance are rejected.

For an agent with a grant for one exact local page, send `reviewedUrl` and
`coldLoads: 1` and omit both `routePath` and `path`. The reviewed URL must use
HTTP with a loopback host, an explicit UI port and a declared canonical route.
The owner compares the origin to scenario discovery before starting Lighthouse.
For example, a grant for `http://localhost:8100/runs` excludes
`http://127.0.0.1:8100/runs`. Verify the sole returned page URL against the
grant. An older owner rejects the missing route. Do not retry with a broader
selection.

Each load starts with a fresh browser. An ephemeral proxy admits one HTTP
document on that scenario's loopback UI port and same-origin static assets.
Cookies, redirects, frames, API requests, sockets and external resources are
blocked. A failed or redirected main document stops Lighthouse immediately.
A blocked static asset leaves the document eligible for measurement.
Each browser load is limited to 1,024 proxy requests to interrupt
runaway retries. This measures the anonymous page shell. A journey with live data
or authentication needs separate evidence.

Require `scope` to be `LIGHTHOUSE_SCOPE_ANONYMOUS_LANDING` and label the
result as anonymous landing-page health. Accept a score only when the
scenario, route, completed count and single page also match. Three loads produce medians for
performance, accessibility, best practices and SEO. `lcpMs` is present when
every load reports largest contentful paint. `errorViolations` contains the
blocking subset of `violations`. Accessibility remains observational here.
An incomplete run reports the number of verified loads and no page score.

Run the two-port isolation check from `scenarios/performance-health/api`
with the local dependencies described above.

```sh
PH_TEST_LOCAL_LIGHTHOUSE=1 go test -mod=readonly -count=1 ./internal/lighthouse -run '^Test(ReviewedRoute|ReviewedURL|RejectedDocument)InChrome$'
```
