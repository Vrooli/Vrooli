# Configuration reference

## API process

| Variable | Use | Default |
| --- | --- | --- |
| `API_PORT` | HTTP listener port | lifecycle-assigned; local fallback `15000` |
| `SCENARIO_DATA_DIR` | Set by lifecycle where configured; storage resolver owns path selection | resolver-managed scenario data root |

Connection state resolves through api-core storage classes and the service declaration. Authentication is loaded from the scenario authentication environment and managed Cloudflare/Web Console assertion configuration; never invent an identity header.

## MCP

MCP server definitions and credential variable references are private local configuration owned by `mcpcatalog`. Public built-ins use fixed reviewed destinations. Keep values in the credential authority or private owner configuration, not manifests or source.

## Test policy

`.vrooli/testing.json` declares strict Go lint, Go API/CLI Unit Health roles, and requirements sync. Use Test Genie as the authoritative suite runner.
