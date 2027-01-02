# Architecture

## System boundary

Integration Hub owns supported connection metadata, owner binding state, provider acceptance observations, and local MCP health/call receipts. Credential Authority owns secret values and versions. API Library owns external directory discovery, attribution, snapshots, and trust classification. Web Console presents owner controls and proxies checks.

## Runtime shape

The Go API exposes generated `common.v1.integrations.ConnectionService` Connect RPC plus bounded HTTP handlers for reviewed provider checks, public MCP checks, bound web search, Google OAuth, and internal consumer resolution. The Go CLI uses the same catalog and service contracts for offline discovery and owner actions. `packages/cli-core/keycatalog` owns shared provider metadata; `packages/cli-core/mcpcatalog` owns built-in MCP metadata.

## Trust boundaries

Authentication derives owners from verified human identity. Mutations require an independent human. Consumer reads require declared service identity and scope. Directory search results cannot register connectors or receive credentials. Tool descriptions and responses remain untrusted input.

## See also

- [Domains](DOMAINS.md)
- [Data ownership](DATA.md)
- [Integration contracts](INTEGRATIONS.md)
- [Internal seams](../internal/SEAMS.md)
