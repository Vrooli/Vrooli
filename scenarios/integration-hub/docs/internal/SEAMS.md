# Boundary and test seams

| Boundary | Owner | Contract | Test evidence |
| --- | --- | --- | --- |
| Connection state | Integration Hub | Owner-scoped metadata and bindings; no credential values | `api/hub_test.go`, `api/key_lifecycle_test.go` |
| Credential values | Credential Authority | Versioned provision/status/delete operations | `api/credential_authority_store_test.go` |
| Provider health | Shared key catalog + Hub | Fixed reviewed endpoint, bounded request, version-bound result | `api/provider_check_test.go` |
| MCP health/calls | `mcpcatalog` + Hub/CLI | Explicit network action, separate protocol/tool/call receipts | `api/mcp_checks_test.go`, `cli/mcp_test.go` |
| Web Console | Web Console | Owner UI and signed assertion forwarding | `scenarios/web-console/api/mcp_checks_test.go`, integration Hub client tests |
| External discovery | API Library | Attribution, freshness, trust; no direct connector creation | API Library discovery tests |
| Google Mail | Hub + Credential Authority + Mail | Verified OAuth candidate and current scopes/binding | `api/mail_hub_journey_test.go`, Gmail proxy tests |

Use injected transports, clocks, fake credential authority, temporary data roots, and synthetic OAuth providers. Live tests are opt-in and must never use owner secrets in automated suite runs.
