# Quickstart

## Start and check

```bash
vrooli scenario start integration-hub
vrooli scenario wait integration-hub
integration-hub status --mcp-only
integration-hub find firecrawl
```

The wait command is the startup readiness check. A healthy API does not imply that an owner is signed in, credentials exist, or a provider accepted them.

## Open the management view

Open Web Console → Integrations. The public MCP panel displays saved health receipts and contacts a server only after an explicit Check action. For owner connections, sign in with a verified human identity.

## Set up a provider

Choose a connector with `integration-hub connectors`, then create a connection using a private stdin stream. Do not put credential values in command arguments, environment files committed to source, logs, or docs. Run the connector’s provider check only when the owner approves a real request. See [the operator guide](START-HERE.md).
