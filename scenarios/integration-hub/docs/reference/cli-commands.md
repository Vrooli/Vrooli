# CLI command reference

Run `integration-hub --help` or a command’s `--help` for the installed version’s exact flags.

- `find [query] [--json]`: offline task-first managed connector and MCP tool search.
- `connectors`: print supported credential connector metadata.
- `status [--mcp-only|--connections-only] [--attention] [--connector ID] [--json] [--check]`: inspect local evidence; checks are explicit.
- `status --mcp-only --refresh-public`: contact eligible public servers and record protocol/tool evidence.
- `mcp list|find|tools|call`: inspect reviewed MCP endpoints and make one bounded, explicit call.
- `create`, `rotate`, `probe`, `verify`, `bind`, `unbind`, `revoke`, `delete`: owner-authorized connection operations. Supply secret values via private stdin, never argv.
- `google profile-get|profile-put|start|candidate-list|candidate-get|candidate-select`: owner-bound Google OAuth setup.

See the [operator guide](../START-HERE.md) for lifecycle, trust boundaries, status meanings, and examples.

`status --json` emits schema version 2. In `managed_connectors`, `connections` is an integer only when `connection_source` is `available`; it is `null` when owner connection status is unavailable or skipped. Do not interpret an inaccessible connection store as an empty account list.
