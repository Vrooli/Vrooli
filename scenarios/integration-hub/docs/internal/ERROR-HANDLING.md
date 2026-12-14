# Error handling

Return generic responses at credential and OAuth boundaries; record safe reason codes and actionable owner steps without provider bodies, secrets, codes, or tokens. Provider check states distinguish rejected credentials, quota/billing, permission, rate limit, timeout, and unavailable. MCP responses distinguish source unavailable, protocol failure, tool drift, and call failure.

A failed check must not erase a previous valid observation. Mutations use idempotency identifiers and reconcile uncertain outcomes through current state before retry. A timeout after an external request may mean the provider completed the operation; do not retry automatically. HTTP encoding/write failures are logged by shared server boundaries and never expose internal details.
