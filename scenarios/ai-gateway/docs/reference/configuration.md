# Configuration — AI Gateway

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
| `LPBS_AI_DOOR_URL` | unset in standalone mode | Registers the hosted AI door adapter. Bundled desktop apps supply their configured LPBS URL automatically; its LPBS-issued `vrooli/ai-device:key` stays in the native credential authority. |
| `LPBS_METERED_INFERENCE_URL` | unset | Enables account-funded Web Console commands on `vrooli-credits` through LPBS. LPBS requires both the signed-in consumer bearer and the separately signed Web Console principal. The request carries one operation ID and at most one provider call. Configure this alongside the hosted coding door when both routes are offered. |
| `VROOLI_HOSTED_SPEECH_POLICY_PATH` | unset | Enables declared private batch speech routes using the same versioned policy file as Audio Tools and LPBS. |
| `API_TOKEN` | unset | Shared bearer token for CLI ↔ API auth (only enforce in production deployments). |
| `UI_BASE_URL` | (resolved by `@vrooli/api-base`) | External UI URL when the scenario is iframe-embedded. |

The browser UI does not read `API_PORT` directly. It resolves API calls through
the UI origin, and `ui/server.js` proxies `/api/*` plus the scenario's Connect
RPC namespace to the API process using the lifecycle-provided `API_PORT`.

### Private hosted speech receipt service

Each declared feature pins a receipt origin, provider, model, maximum receipt
cost, and work timeout. A missing policy leaves the private batch route
unmounted. Gateway resolves the declared features' operator credentials from
Credential Authority at startup under `vrooli/ai-gateway`. Use
`hosted-stt-receipt-token` for transcription and `hosted-tts-receipt-token` for
preset synthesis. If a declared credential or the policy is invalid, Gateway
exits with a startup error before opening its database or inspecting resources.
Gateway resolves the current credential again before each supplier request.
Rotation takes effect on the next dispatch. If Credential Authority reports a
revoked or unavailable binding, Gateway skips dispatch and returns a pending
outcome for LPBS reconciliation.

Gateway sends canonical JSON using `POST /v1/hosted-speech/transcribe` or
`POST /v1/hosted-speech/synthesize` at the pinned origin. The destination must
support HTTPS or explicitly use a literal loopback address for HTTP. Requests
carry a feature-specific bearer and the operation's `Idempotency-Key`.

The private request must include positive `max_cost_micros` matching the
LPBS-signed credit assertion. Gateway sends the lower of that amount and the
configured route limit in `X-Vrooli-Max-Cost-Micros`. The receipt service must
enforce this limit before billable work and implement idempotent dispatch.
Gateway rejects any successful receipt above the limit. A successful response is HTTP 200 with an
`application/json` receipt containing the declared provider and model,
`receipt_id`, an explicit measured `cost_micros`, and the measured
`processed_samples` or `processed_units`. Transcription includes `text`
and can report a contiguous input prefix. Synthesis includes complete canonical
24 kHz mono PCM16 WAV and its declared preset, format, and language. Gateway
checks the returned measurements and leaves invalid or uncertain results for
LPBS reconciliation.

### Scenario-prefixed CLI variables

`cli-core` derives a standard set of env vars from the scenario name.
For `ai-gateway` the prefix is the scenario id upper-cased with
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
2. `${XDG_CONFIG_HOME}/vrooli/ai-gateway/config.json`
3. `~/.vrooli/config/ai-gateway/config.json`
4. `~/.config/vrooli/ai-gateway/config.json`

File shape:

```json
{
  "api_base": "http://localhost:15001/api/v1",
  "token": "optional-auth-token"
}
```

Set values via the CLI rather than editing the file directly:

```bash
ai-gateway configure api_base http://localhost:15001/api/v1
ai-gateway configure token TOKEN_VALUE
```

## API-base resolution precedence

When the CLI calls the API, the base URL is resolved in this order
(first match wins):

1. `--api-base <url>` flag
2. Scenario-prefixed env vars (above)
3. CLI config file (`api_base` field)
4. Vrooli lifecycle port detection (`vrooli scenario port ai-gateway API_PORT`)
5. Compile-time default (only set if explicitly configured in `app.go`)

If none of these resolve, the command exits with an actionable error
("API not available — try `--auto-start` or `vrooli scenario start
ai-gateway`").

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

The React/Vite template requires the roles listed in the testing profile:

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
