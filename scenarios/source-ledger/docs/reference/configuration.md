# Configuration — Source Ledger

How this scenario is configured — lifecycle environment, the reviewable policy
file, per-scope database overrides, the `.vrooli/service.json` manifest, and
the per-user CLI config file.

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
ports as outbound source ports. See the [project-level port allocation
reference](../../../docs/reference/port-allocation.md) for the full policy.

### Optional overrides

| Variable | Default | Purpose |
|---|---|---|
| _(none)_ | — | The SQLite file location is **not** configurable through the environment. It is resolved from the scenario's own identity by `api-core/storage`, so no inherited variable can point one scenario at another's database. To relocate storage for a test run, set `VROOLI_STORAGE_ROOT`, which redirects the whole class tree and stays scenario-agnostic. |
| `VROOLI_MEMORY_TEAM_ACCESS` | unset | Set to `true` in both Source Ledger and Vrooli Memory to enforce team ingress authorization. |
| `VROOLI_AUTH_PROVIDERS` | native scenario authenticator | Verified identity for shared network ingress in team mode. |
| `UI_BASE_URL` | (resolved by `@vrooli/api-base`) | External UI URL when the scenario is iframe-embedded. |

`VROOLI_MEMORY_TEAM_ACCESS` controls ingress enforcement; stored team corpus policies remain enforced.

## Ledger policy

Policy defaults live in `scenarios/source-ledger/.vrooli/ledger-policy.json`.
Sparse per-scope overrides live in the database `scope_policies` table. The
resolution order is scope override → file default → compiled built-in. Every
readback reports the effective value and its origin (`scope-override`,
`file-default`, or `built-in`). Writes invalidate the scope cache, so the next
wake observes a change without restarting Source Ledger.

The controls are `frontierTarget`, `wakeBudgetLines`, `wakeBudgetChars`,
`maxEntryLines`, and `maxEntryChars`. The file also carries one engine-wide
setting that is not a per-scope override: `summaryMaxOutputTokens`, the
generation ceiling for a compaction summary (default 768; omit it to use the
default). It is a ceiling, not a target, so raising it costs nothing for
summaries that finish sooner. Wake enforces both units at per-entry and
whole-view levels; the first reached ceiling governs. Pins keep ordering
priority but remain subject to the whole-view ceilings.

```bash
source-ledger policy show --scope team:marketing-crew
source-ledger policy set --scope team:marketing-crew --max-entry-chars 200 --wake-budget-chars 12000
source-ledger policy reset --scope team:marketing-crew
```

Facet vocabulary policy is changed through the scoped Connect API and the
Vocabulary page; it is deliberately not a second CLI policy path. The
`FacetsService.SetFacetPolicy` mutation accepts an existing `facet_id`, one of
`retain`, `compact`, `expire-on-resolution`, or `pinned-or-review`, and the
facet's `compaction_eligible` flag and non-negative `resident_budget`. The
mutation is transactional, scope-checked, and changes future retention and
residency decisions without rewriting journal rows or derived history. A
successful response returns the updated facet definition so operators can
verify the effective value immediately.

The Vocabulary page submits each edited facet through that API and reports a
single save result. If an operator needs to automate the change, call the
generated Connect endpoint directly rather than editing `facet_policies` or
the SQLite file.

The browser UI does not read `API_PORT` directly. It resolves API calls through
the UI origin, and `ui/server.js` proxies `/api/*` plus the scenario's Connect
RPC namespace to the API process using the lifecycle-provided `API_PORT`.

### Scenario-prefixed CLI variables

`cli-core` derives a standard set of env vars from the scenario name.
For `source-ledger` the prefix is the scenario id upper-cased with
hyphens replaced by underscores (so `my-scenario` → `MY_SCENARIO`).
The following are recognised, in precedence order (first-found wins);
substitute your scenario's prefix for `<PREFIX>`:

| Purpose | Variables |
|---|---|
| API base URL | `<PREFIX>_API_BASE`, `<PREFIX>_API_URL`, `API_BASE_URL`, `VITE_API_BASE_URL` |
| API port | `<PREFIX>_API_PORT` |
| API token | `<PREFIX>_API_TOKEN`, `VROOLI_API_TOKEN` |
| Config dir | `<PREFIX>_CONFIG_DIR`, `VROOLI_CLI_CONFIG_DIR` |
| HTTP timeout | `<PREFIX>_HTTP_TIMEOUT`, `VROOLI_HTTP_TIMEOUT` |

> **Do not** set the un-prefixed `API_PORT` for a CLI invocation —
> when CLIs run inside web-console terminals it leaks across scenarios.
> Use the scenario-prefixed form or the `--api-base` flag.

## Memory categories

Source Ledger loads the category catalog at startup. Give each category a stable `id`, a display `name`, search `aliases`, a `definition`, and positive `examples`. Optional `sources` identify typed imports by their journal kind and append request-key prefix. Names and aliases must resolve to a single category. [Category catalog](../../.vrooli/memory-categories.json)

Restart Source Ledger after editing the catalog. Display edits preserve existing matches. A change to a definition, examples, or typed sources starts a new classification pass for that category. The worker reads durable journal positions and calls AI Gateway's `decide.memory-observation` role with a local-only profile. It reserves capacity for new observations and retries while it backfills older ones. Category recall fills in as decisions become available for the current definition.

The classification notice stream delivers matching observations captured with `vrooli-memory remember` and entries that carry an explicit routing hint. Historical work records and imported evidence remain available to category recall. Investigator account publications remain available through recall and zoom without generating another intake notice.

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
each domain's tables and is embedded into the binary through Go's embed directive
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
2. `${XDG_CONFIG_HOME}/vrooli/source-ledger/config.json`
3. `~/.vrooli/config/source-ledger/config.json`
4. `~/.config/vrooli/source-ledger/config.json`

File shape:

```json
{
  "api_base": "http://localhost:15001/api/v1",
  "token": "optional-auth-token"
}
```

Set values via the CLI rather than editing the file directly:

```bash
source-ledger configure api_base http://localhost:15001/api/v1
source-ledger configure token "<token>"
```

## API-base resolution precedence

When the CLI calls the API, the base URL is resolved in this order
(first match wins):

1. `--api-base <url>` flag
2. Scenario-prefixed env vars (above)
3. CLI config file (`api_base` field)
4. Explicit `SOURCE_LEDGER_API_PORT`
5. The owner-only Unix socket for the selected instance on Linux and macOS. Other platforms use Vrooli lifecycle TCP port discovery.

Use `--instance <name>` for a named local instance. A missing private socket
returns a connection error with start and recovery guidance. Explicit HTTP
targets use the shared API and its corpus-grant checks.

Clear a saved HTTP base with `source-ledger configure api_base ""` to resume
using the private default after removing API base and port environment overrides.

### Private browser session

Run `source-ledger browser` and open the one-time link in a browser on that
machine within two minutes. Keep the command running for the session. The
session expires after eight hours or when the terminal command stops. The
local browser can read and append to personal corpora. Corpus access policy,
audit and installation administration require the owner CLI. Web Console and
other shared proxies continue to use authenticated network ingress.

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

The React/Vite template requires several roles:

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

## Corpus access

Personal installation access is open by default, including over TCP. Set
`VROOLI_MEMORY_TEAM_ACCESS=true` on both services for a team deployment. In
team mode network clients need verified identity and corpus grants; the local
CLI can use OS-private ingress for personal operations. Explicit team corpus
policies remain enforced even when the installation is in its default mode.

Use `source-ledger scopes access <scope> --json` to inspect a snapshot. Use
`source-ledger scopes replace-access <scope> --policy-file <path>
--expected-revision <revision> --reason <reason>` to install a complete reviewed
replacement. A corpus without a replacement starts at revision 0. The policy
file uses protobuf JSON, including RFC 3339 timestamps. For a new team corpus,
create a named scope first, then supply a policy such as:

```json
{
  "mode": "team",
  "tenant": "example-workspace",
  "owner": "owner-subject",
  "ownerProvider": "scenario_authenticator",
  "ownerIssuer": "scenario-authenticator",
  "validUntil": "2030-01-01T00:00:00Z",
  "grants": [
    {
      "principalKind": "agent",
      "provider": "agent_provenance",
      "subject": "exact-run-id",
      "permissions": ["read"],
      "expiresAt": "2029-12-31T00:00:00Z"
    }
  ]
}
```

Choose a validity window that matches the deployment's revocation bound. Use
the issuer and realm from the verified human credential for human grants and
the owner binding. The human realm is empty when the issuer supplies no realm.
Grant permissions are `read`, `append`, `audit` and `manage`. Each still
requires its corresponding scenario capability. Revocation replaces the
snapshot with the grant removed. Expiry denies team requests even during an
identity or policy distribution outage. Private personal requests keep
working across that expiry. Run `source-ledger browser`, or open **Private
browser sessions** in the native Web Console's **Settings → Integrations**.
The private link is single-use and expires after two minutes. Native Web
Console verifies the local desktop credential before issuing it. Browsers
using a shared Web Console endpoint use verified network credentials and
corpus grants.
