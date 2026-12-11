# Configuration — Unit Health

How this scenario is configured — env vars consumed by the binaries,
the `.vrooli/service.json` manifest, and the per-user CLI config file.

The lifecycle (`vrooli scenario start`, `make start`) sets every
required variable automatically. You only need this reference when
running a binary by hand or when a scenario adds a new variable.

## Test-kind isolation profiles

`unit.policy_profile.policy_classes[*].test_kind` describes the test boundary,
not a promise that every host can enforce it. Class `hermetic` settings apply
even without a resource `runner_profile`. Explicit class network/filesystem
settings take precedence over runner defaults.

| Test kind | Execution boundary |
|---|---|
| `pure`, `domain` | Network denied, workspace read-only, temporary root and environment restoration requested. Permissive network/workspace overrides are refused. Unsupported host capabilities fail before launch. |
| `local-integration` | In-process or isolated local collaborators. Declare required network/filesystem access explicitly. Network `allow` is not hermetic; `allow_declared` requires host support and never falls back to `allow`. |
| `live-system`, legacy `integration`/`workflow` | Excluded from Unit Health command execution, including typecheck scripts. Use Test Genie integration/workflow execution with verified leased test storage for live SQL and file mutations. |
| Legacy `unit`, `component`, `repository`, `typecheck` | Retain their explicit policy settings; the name alone does not certify isolation. |

Network denial can deny loopback too. A local HTTP test that requires loopback
must declare supported transport semantics or use an explicit network-allow
integration profile without claiming hermetic execution. Unknown policy values
are rejected rather than treated as permissive defaults.

Temporary-root routing sets child temporary-storage locations and cleans them
after execution; it does not by itself prevent arbitrary filesystem writes.
Workspace-readonly enforcement is a separate host capability. Use temporary
files/databases for local integration, register cleanup, and avoid primary
storage. Live mutations require the existing [routed test-storage
contract](../../../test-genie/docs/reference/routed-test-db.md); restarting an app or
setting a test-mode label is not proof of a lease.

The bounded executor enforces cancellation and process cleanup where supported.
Fake clocks are appropriate for deterministic domain time; they do not prove
real scheduling, socket readiness, process deadlines, or cleanup behavior.
Use bounded real-time integration fixtures for those contracts, not sleeps as
readiness assertions.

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

### Scenario-prefixed CLI variables

`cli-core` derives a standard set of env vars from the scenario name.
For `unit-health` the prefix is the scenario id upper-cased with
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
for the per-seam table including `runhistory.Schema` and
`database.SystemSchema`.

## CLI config file

The scenario CLI persists per-user configuration to a JSON file.
Resolution order (first match wins):

1. `${<PREFIX>_CONFIG_DIR}/config.json` (the scenario-prefixed env var; see "Scenario-prefixed CLI variables" above)
2. `${XDG_CONFIG_HOME}/vrooli/unit-health/config.json`
3. `~/.vrooli/config/unit-health/config.json`
4. `~/.config/vrooli/unit-health/config.json`

File shape:

```json
{
  "api_base": "http://localhost:15001/api/v1",
  "token": "optional-auth-token"
}
```

Set values via the CLI rather than editing the file directly:

```bash
unit-health configure api_base http://localhost:15001/api/v1
unit-health configure token "<token>"
```

## API-base resolution precedence

When the CLI calls the API, the base URL is resolved in this order
(first match wins):

1. `--api-base <url>` flag
2. Scenario-prefixed env vars (above)
3. CLI config file (`api_base` field)
4. Vrooli lifecycle status and port detection (`vrooli scenario status unit-health --json`)
5. Compile-time default (only set if explicitly configured in `app.go`)

If none of these resolve, the command exits with an actionable error
("API not available — try `--auto-start` or `vrooli scenario start
unit-health`").

## Test/CI configuration

| File | Owns |
|---|---|
| `.vrooli/testing.json` | Test categories — lint, unit, business checks (endpoints, CLI commands), Lighthouse, bundle size |
| `.vrooli/lighthouse.json` | Lighthouse pages, thresholds, Chrome flags |
| `.vrooli/endpoints.json` | API endpoint manifest (path, method, status codes, request/response shapes, CLI mapping) |
| `.github/workflows/test.yml` | CI gate — UI lint + test, Go vet + race + coverage, E2E binary smoke |

These files are read by tooling (`vrooli scenario test`, `test-genie`,
the doc viewer) — keep them in sync with the code they describe.

## Unit testing policy profile

Unit Health's policy-profile contract is a joined contract, not a
surface inventory. The participating owners are:

| Owner | Source | Responsibility |
|---|---|---|
| Unit Health | built-in resolver defaults | Canonical language/framework defaults, default coverage floors, unsupported-language behavior, and stable finding codes. |
| Template | `.vrooli/testing.json` `unit.policy_profile` | Template identity, required roles, policy classes, coverage targets and committed floors, projection expectations, customization rules, and waiver metadata. |
| Code Facts | `DescribeCodeFacts` surfaces and parse units | Observed API, CLI, UI, and additional code surfaces present in the target scenario. |

`.vrooli/testing.json` must not enumerate the actual surfaces a scenario has.
Observed surfaces come from Code Facts, with Unit Health's filesystem fallback
used only as an explicitly degraded inventory when Code Facts is unavailable or
empty. The profile declares the policy that applies to those observed surfaces.

### Canonical shape

The canonical location is:

```json
{
  "unit": {
    "policy_profile": {
      "version": "2.0.0",
      "template": {
        "id": "react-vite",
        "scenario_class": "react-vite"
      },
      "required_roles": [
        { "role": "api", "policy_class": "go_service" },
        { "role": "cli", "policy_class": "go_cli" },
        { "role": "ui", "policy_class": "react_vite_ui" }
      ],
      "policy_classes": {
        "go_service": {"adapter": {"id": "go", "version": "1.0.0"}, "runner_profile": "default", "test_kind": "unit", "hermetic": {"network": "allow", "filesystem": "workspace", "restore_environment": true}},
        "go_cli": {"adapter": {"id": "go", "version": "1.0.0"}, "runner_profile": "default", "test_kind": "unit", "hermetic": {"network": "allow", "filesystem": "workspace", "restore_environment": true}},
        "react_vite_ui": {"adapter": {"id": "react-vitest", "version": "1.0.0"}, "runner_profile": "default", "test_kind": "unit", "hermetic": {"network": "allow", "filesystem": "workspace", "restore_environment": true}, "projection": {"settings": {"environment": "jsdom", "setup_files": ["./src/test-setup.ts"]}}}
      },
      "runner_profiles": {
        "default": {"cpu_weight": 1, "memory_bytes": 0, "max_workers": 1, "timeout_seconds": 600, "no_output_timeout_seconds": 60, "sharding": "none", "network": "allow", "filesystem": "workspace"}
      },
      "customization": {
        "mode": "monotonic",
        "waivers": []
      }
    }
  }
}
```

`unit.policy_profile` is the canonical unit-infrastructure contract for
template-derived scenarios. Test Genie orchestration controls such as `phases`,
`presets`, `lint`, `business`, and `performance` remain top-level testing
configuration; they do not replace the unit policy profile.

`projection.settings` is intentionally opaque to the generic policy schema.
The selected versioned adapter validates and interprets its keys. For example,
the React/Vitest adapter owns `environment`, `setup_files`, and
`coverage_provider`; a future adapter may define a different settings shape
without adding framework vocabulary to the Unit Health kernel.

### Resolver precedence

For each Code Facts observed surface, Unit Health resolves one effective policy
in this order:

1. Exact required role match. A surface whose kind/id/path corresponds to a
   required role uses that role's policy class and role-specific expectations.
2. Explicit profile match. Additive policy rules may target an extra role,
   path, framework class, or language when a scenario intentionally adds a
   surface beyond the template baseline.
3. Framework class match. Known framework evidence such as React/Vite maps to
   the matching Unit Health class when the profile does not name the role.
4. Language default. Supported languages without template policy use Unit
   Health defaults: Go uses `go test`, TypeScript/Vite uses Vitest, Python uses
   pytest, and Bash uses bats.
5. Unsupported or ungoverned fallback. Unknown languages or known languages
   with no acceptable framework receive a stable finding instead of being
   silently skipped.

Required roles are checked separately from observed surfaces. For a
react-vite-derived scenario, `api`, `cli`, and `ui` must be present unless a
valid waiver exists.

### Monotonic customization

Scenario-local policy may be equal to or stricter than the template baseline.
Examples of stricter changes include higher coverage floors, more required
coverage reporters, additional test utility roots, additional projection
checks, and extra additive surface policies.

Weakened policy is invalid unless it carries a formal waiver with:

- `reason`: why the weaker rule is acceptable now
- `owner`: accountable person or team
- `expires_at` or `revisit`: a concrete time or trigger
- `finding`: the Unit Health finding code/evidence the waiver addresses

Waivers do not change Code Facts discovery. They only explain why a specific
policy violation is temporarily accepted, and expired or malformed waivers are
reported as policy findings.

Unit Health validates waiver governance as part of the profile contract:
`finding` must name a known finding code, `reason`, `owner`, and `evidence`
must be concrete, and a waiver must either carry a future `expires_at`
timestamp/date or a specific `revisit` trigger.

### Coverage target and committed floor

Each policy class's `coverage` block carries two different numbers, and Unit
Health is the only thing that enforces either of them:

```json
"coverage": {
  "minimum_percent": 85,
  "committed": {"lines": 78, "statements": 78, "functions": 73, "branches": 65}
}
```

| Field | Meaning | Effect |
|---|---|---|
| `minimum_percent` | The policy **target**. | Coverage below it is recorded debt: a `LOW_COVERAGE` warning naming every metric below target with its measured value. It never fails the phase. |
| `committed` | The scenario's **committed floor** per metric (`lines`, `statements`, `functions`, `branches`). | After a passing coverage run, any metric more than one point below its floor fails the unit phase with `COVERAGE_BELOW_COMMITTED` (measured, committed, and target values in the finding). A committed metric the artifact does not report also fails; the gate fails closed. The one-point margin absorbs run-to-run noise from asynchronous tests; a real regression moves coverage further. |

A class without `committed` is measured and reported but not gated. React/Vite
UI classes are gated by default: one without a floor gets
`COVERAGE_COMMITMENT_BEHIND` ("no committed coverage floor"), and the ratchet
fix below adopts its measured baseline. Go classes are advisory until a
scenario writes a commitment for them.
Unit Health judges only artifacts written by the run's own coverage command:
a dry run, a fast test-only run, or a failed test command never produces a
coverage verdict (the failed tests are the finding).

The floor is a ratchet toward the target. `COVERAGE_COMMITMENT_BEHIND` (info)
reports a floor that measured coverage has outgrown (or a missing UI floor), and
`unit-health fix apply <scenario> --rules COVERAGE_COMMITMENT_BEHIND` raises it
to the measured value rounded down to a whole percent, capped at
`minimum_percent`. The ratchet never lowers a floor; lowering one is a
reviewed hand edit of `.vrooli/testing.json`, not a fix.

Native runner thresholds are a second owner and are projection drift (see
below). `unit-health fix apply <scenario> --rules UNIT_POLICY_PROJECTION_DRIFT`
moves a native Vitest gate into the policy: it reads the workspace's
`coverage/coverage-summary.json`, writes `committed` at the measured baseline
(capped at the target, or at a stricter native value), and deletes
`test.coverage.thresholds` in the same change. Without a readable coverage
artifact it keeps the native gate and says why, so a workspace is never left
ungated. Run the scenario's coverage command first.

### Native projections

The profile is the desired policy. Native files prove whether the workspace
actually projects that policy:

| Surface | Projection examples |
|---|---|
| UI | `package.json` Vitest dependency and `test`/`test:coverage` scripts; jsdom, setupFiles, V8 coverage, reporters, include/exclude, and `reportOnFailure` in the config Vitest loads (an explicit `--config` in `test:coverage`, else `vitest.config.*` before `vite.config.*`); no `test.coverage.thresholds`; `src/test-utils`, canonical render helper, tests using that helper instead of direct Testing Library `render`, production import ban. |
| API | `go test` coverage command compatibility, `internal/testutil` root, test helper production-import guard, injectable seam coverage. |
| CLI | `go test` coverage command compatibility, `cli/internal/testutil`, CLI production-import guard, smoke tests for app/help/version. |

Policy errors and projection drift are different failures. Invalid or weakened
declared policy is reported against `.vrooli/testing.json`; native config that
does not satisfy a valid policy is reported against the native file.

### Finding vocabulary

The hard cutover adds these stable finding classes before maturity mapping:

| Code | Class | Meaning |
|---|---|---|
| `UNIT_POLICY_PROFILE_INVALID` | schema | The profile is unreadable, unsupported, or violates the testing schema. |
| `UNIT_REQUIRED_ROLE_MISSING` | role | A required role such as `api`, `cli`, or `ui` was not observed by Code Facts. |
| `UNIT_SURFACE_UNGOVERNED` | governance | Code Facts observed a surface that has no explicit policy and no supported Unit Health default. |
| `UNIT_POLICY_WEAKENED` | policy | Scenario-local policy is weaker than the template baseline. |
| `UNIT_POLICY_WAIVER_INVALID` | governance | A waiver is malformed, expired, missing ownership, or does not reference evidence. |
| `UNIT_POLICY_PROJECTION_DRIFT` | projection | Native config or test infrastructure does not project the effective policy, including native coverage thresholds that restate `coverage.committed`. |
| `COVERAGE_BELOW_COMMITTED` | coverage gate | Tests passed but a metric fell below `coverage.committed`; blocking. |
| `COVERAGE_COMMITMENT_BEHIND` | coverage ratchet | Measured coverage has earned a higher committed floor; advisory. |

Existing framework, coverage, architecture, quality, execution, and dependency
codes remain in use for concrete workspace failures. The new codes identify
contract ownership failures and should carry expected/observed/evidence fields
that explain whether the declared policy, discovered surface set, or native
projection is at fault.

### Non-goals

- `.vrooli/testing.json` is not a source of truth for actual surfaces.
- Unit Health does not generate native config files in this cutover.
- Test Genie does not reimplement policy resolution; it preserves config
  compatibility and delegates unit validation to Unit Health.
- L4/L5 advisory quality signals stay advisory unless a separate hardening pass
  proves a precise blocking rule.

## Cross-references

- [`QUICKSTART.md`](../QUICKSTART.md) — boot the scenario in 5 minutes
- [`api-endpoints.md`](api-endpoints.md) — endpoint reference
- [`cli-commands.md`](cli-commands.md) — CLI command reference
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for env/port/lifecycle issues
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — why these surfaces exist

### TypeScript server surfaces

A TypeScript sidecar, worker, API, job or runtime surface may use the Node/Jest
adapter when its manifest supplies Jest and test scripts. Language alone does
not make that server a React/Vite UI. UI surfaces retain the canonical Vitest
policy; required roles, coverage floors and declared runner limits still apply.
