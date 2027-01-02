# Brand Manager configuration

## Environment variables

| Input | Purpose |
|---|---|
| `API_PORT`, `UI_PORT` | Lifecycle-assigned listeners. The UI server uses the API port for proxy routing. |
| `VROOLI_ROOT` | Repository root used to locate the original database and logo studies during migration |
| `VROOLI_STORAGE_NAMESPACE` | API Core instance namespace for managed data |
| `ASSETS_PATH` | Optional external directory for original asset bytes. Back it up separately. Managed ZIP creation requires assets inside the workspace. |
| `SCENARIOS_PATH`, `SCENARIOS_DIR` | Overrides for the existing Connect apply and discovery services. Manual delivery resolves targets through Repository Contract. |
| `OLLAMA_URL`, `OPENROUTER_API_KEY` | Provider configuration supplied by the runtime. Keep keys out of source and saved artifacts. |
| `BRAND_MANAGER_API_TOKEN`, `VROOLI_API_TOKEN` | Optional CLI credentials for endpoints that require authentication |
| `BRAND_MANAGER_HTTP_TIMEOUT`, `VROOLI_HTTP_TIMEOUT` | CLI request timeouts |

## Service manifest (`.vrooli/service.json`)

The [service manifest](../../.vrooli/service.json) declares lifecycle steps, health probes, optional resources and the Image Tools dependency. Start through the scenario lifecycle. Changing a display preference or release policy belongs in workspace settings.

The `outside` array identifies apps distributed externally. With `stop` enabled, a warning can block an external app unless the question is disabled through `m` or set aside with a note under `muted` keyed by `scenario|question`. Internal apps retain advisory findings. Review this list before treating a passing test as release evidence.

## Schema bootstrap

`workspace.IndexDSN` resolves the managed index. On first startup it can snapshot the previous scenario-local database. API Core initializes module schemas before workspace migration. `studies.json` records the completed import. Startup replays incomplete workspace commits and repairs missing lookup rows. Keep `index.db` with the library because it also contains asset and candidate metadata.

An active location override is stored under `library-control/active.json` in the default namespace. An unavailable selected volume prevents opening the library. See the [runbook](../operations/RUNBOOK.md) before moving data.

## CLI config file

Run `brand-manager configure` to inspect the active configuration privately. CLI Core reads `config.json` from `BRAND_MANAGER_CONFIG_DIR`, then `VROOLI_CLI_CONFIG_DIR`, then the OS user configuration location. The normal Linux path is `~/.config/vrooli/brand-manager/config.json`. Existing legacy configuration directories are recognized. The file can hold an `api_base` and credentials.

## API-base resolution precedence

1. Explicit command override.
2. `BRAND_MANAGER_API_BASE`, `BRAND_MANAGER_API_URL`, followed by eligible `API_BASE_URL` and `VITE_API_BASE_URL` values.
3. Saved `api_base`.
4. `BRAND_MANAGER_API_PORT` on localhost.
5. Lifecycle port discovery.

The CLI has no fixed fallback port. Use `vrooli scenario port brand-manager API_PORT` to check the current instance.

## Test/CI configuration

The scenario suite uses Test Genie. `BRAND_AUDIT` enables replay of the original app icon classifications. `BRAND_MANAGER_REHEARSAL_ROOT` enables the archived migration test. Use the [testing guide](../internal/TESTING.md) for exact commands. Workspace routes reject routed test-mode requests to avoid writes to the live library. Exercise filesystem mutations against isolated fixtures.

## Cross-references

[API endpoints](api-endpoints.md) · [Data ownership](../concepts/DATA.md) · [Integrations](../concepts/INTEGRATIONS.md)
