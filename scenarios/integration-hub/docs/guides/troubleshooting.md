# Troubleshooting

## Hub is unhealthy

Run `vrooli scenario status integration-hub` once and inspect `vrooli scenario logs integration-hub --tail 100`. Check `/health` through the declared lifecycle URL. Do not repeatedly restart while the lifecycle command is still running.

## Connection needs attention

Read the exact state and next action. `credential_authority_unavailable` indicates the secret authority is unavailable; `provider_rejected`, quota, and rate limits are provider evidence. A local storage check is not provider acceptance. Rotate only after confirming the upstream key and owner authorization.

## MCP check or call fails

Use `integration-hub status --mcp-only --json` for cached evidence. An explicit `--refresh-public` checks protocol/tool discovery; it does not invoke a tool. Compare changed tools against the reviewed expected catalog before calling. Do not retry a call with uncertain provider completion until its side effects are understood.

## Owner status unavailable

Owner-scoped operations require a verified independent human session. Agent or CLI callers cannot manufacture owner identity. Missing credentials remain missing until the owner configures them through the supported private credential flow.
