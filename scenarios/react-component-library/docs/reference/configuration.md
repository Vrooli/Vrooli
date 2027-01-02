# Configuration — React Component Library

## Environment variables

The lifecycle assigns listener ports from the [service manifest](../../.vrooli/service.json). CLI environment names and order come from [`StandardScenarioEnv`](../../../../packages/cli-core/README.md#scenario-cli-environment); RCL adds `API_BASE_URL` and `VITE_API_BASE_URL` for legacy callers. Agent-controlled contexts ignore those generic URL overrides. Do not set generic `API_PORT`; use `REACT_COMPONENT_LIBRARY_API_PORT` or `--api-base`.

## Service manifest (`.vrooli/service.json`)

The [manifest](../../.vrooli/service.json) owns service ports, lifecycle, dependencies, and static environment. RCL declares no static environment additions.

## Schema bootstrap

Domain DDL lives in `api/internal/<domain>/schema.sql` and loads through the module registry at startup. See [domain-owned schema](../concepts/ARCHITECTURE.md#domain-owned-schema).

SQLite storage resolves from scenario identity; `VROOLI_STORAGE_ROOT` redirects the whole class tree for tests. Production drops and renames use versioned `api-core/database` migrations.

## CLI config file

Use `react-component-library configure api_base <url>` or `configure token <value>`. The standard CLI config resolver owns the file location; [`cliutil/config.go`](../../../../packages/cli-core/cliutil/config.go) is its source. The stored keys are `api_base` and `token`.

## API-base resolution precedence

`--api-base` → scenario API environment → saved `api_base` → scenario API-port environment → lifecycle port detection → explicit compile-time default. RCL leaves the default empty.

## Test/CI configuration

Test categories live in `.vrooli/testing.json`, Lighthouse settings in `.vrooli/lighthouse.json`, and the generated API inventory in `.vrooli/endpoints.json`. Their owners and CI workflow are the sources; this page does not mirror their tables.

## Cross-references

- [Asset update flow](../guides/asset-update-flow.md) — lifecycle and publishing
- [CLI reference](cli-commands.md) — runtime usage
- [Troubleshooting](../guides/troubleshooting.md) — startup and environment failures
