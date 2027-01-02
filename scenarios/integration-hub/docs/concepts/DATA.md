# Data ownership

## Durable Hub data

`connection-state` stores owner-scoped connection metadata, opaque Credential Authority references, bindings, operation receipts, and provider check timestamps. It must never store credential values. The current implementation is an atomically replaced JSON document in scenario data storage. Its `schema_version` migrates legacy unversioned state to version 1 and rejects newer versions without rewriting them. `oauth-attempt-database` stores short-lived OAuth state digests and candidate/profile metadata in SQLite; OAuth tokens remain in Credential Authority.

## MCP receipts

Public MCP check receipts are private and owner-scoped. Direct-call history stores bounded outcome metadata and schema hashes, not arguments, result bodies, credentials, or raw provider errors. These local catalog receipts are operational cache/evidence, not an external directory source of truth.

## Retention and recovery

Provider checks expire after 24 hours. Connection and OAuth state are durable and require a declared backup/recovery path before production maturity. Database schema changes must use forward migrations once the service is deployed beyond pilot. See [deployment](../operations/DEPLOYMENT.md) and [known problems](../internal/PROBLEMS.md).
