# Integrations

## Dependency Inventory

The [service manifest](../../.vrooli/service.json) declares runtime dependencies and credential bindings. The local account and the dedicated service can see different host stores.

## Vrooli Resources

The managed service stores vault records in PostgreSQL. Desktop mode uses private SQLite. The credential authority resolves declared addresses and supports provisioning and status through the shared client. A project key check uses root manifest declarations only.

## Scenario Dependencies

| Service | Purpose | If unavailable |
|---|---|---|
| Scenario Authenticator | Human sessions | Use a configured local owner path |
| Agent Manager | Signed worker and run identity | Strict agent access requires valid proof |
| Notification Hub | Optional job reminders | Read the pending queue directly |
| Device Control | Protected browser session | Report sign-in unavailable |
| Mail | Bounded retrieval of verification codes | Ask the owner to complete the code step |
| Data Backup Manager | Backup and restore evidence | Show recovery readiness as unverified |
| Vrooli Bridge | Credential delivery to paired nodes | Node delivery commands require an enrolled Bridge session |

## Third-Party Services

An external source registration records metadata and supported actions. An adapter must return live evidence before the app can call it healthy. A browser or HTTP operation must check its destination against the grant.

## Failure Modes

Keep a failed lookup distinct from an absent credential. Never substitute a different host store, user account, browser document or deployment target after a failure. Follow [Troubleshooting](../guides/troubleshooting.md).

## Cross-References

[Architecture](ARCHITECTURE.md), [HTTP API](../reference/api-endpoints.md) and [configuration](../reference/configuration.md).
