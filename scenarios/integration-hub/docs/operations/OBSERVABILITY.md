# Observability

`/health` reports lifecycle readiness, build identity, start operation, uptime, and process metrics. API-core server logs lifecycle transitions and bounded request metadata. Do not log authorization headers, credential values, OAuth codes, query payloads, MCP arguments, or provider response bodies.

Status output separates each MCP source’s availability from matching rows and shows check freshness, protocol state, expected tool differences, and last-call outcome. Provider checks store state and UTC timestamp per credential version and expire after 24 hours.

For operational snapshots, use `integration-hub status --json`, `quality-health audit run integration-hub --json`, and Test Genie run receipts. Health endpoints are readiness signals, not proof of owner authentication or provider authorization.
