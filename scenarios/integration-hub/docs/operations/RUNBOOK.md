# Runbook

## Health check

Run `integration-hub status --mcp-only --json` for local MCP evidence. Use the Web Console owner session for owner connections. Protocol success, credential storage, and provider acceptance are separate states.

## Provider incident

1. Capture provider ID, check time, credential version, and state; never capture the key.
2. Check the provider’s status and quota separately.
3. Retry only after rate-limit or outage guidance allows it.
4. If rejected, ask the owner to rotate via the approved flow and recheck.

## MCP incident

1. Inspect local receipt and source availability.
2. Explicitly recheck only the affected public endpoint.
3. If the tool surface changed, pause calls and review the schema.
4. Preserve the prior receipt when the new request or receipt write fails.

## Recovery

Use `vrooli scenario restart integration-hub`, followed by one wait command. Do not directly edit or remove durable connection state during recovery. Follow the backup and storage-owner procedures once production recovery is enabled.
