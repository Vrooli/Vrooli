# Domains — Integration Hub

This is the canonical map of Integration Hub's product responsibilities.
Update it when a capability, owner, or source boundary changes.

## Domain Inventory

| Domain | Responsibility | Primary Archetype | Owns Data | Surfaces | Source Paths |
|---|---|---|---|---|---|
| connections | Manage verified-owner provider connections, their status, bindings, and idempotent requests. | workflow | Connection metadata and binding references; never credential values. | Connect `ConnectionService`, owner connection routes, CLI | `api/hub.go`, `api/provider_account_resolver.go`, `api/openrouter_verifier.go`, `connectors/` |
| google-oauth | Verify Google identity and consent, stage owner-bound candidates, and claim OAuth attempts once. | workflow | Client profile metadata, candidate metadata, and persisted authorization attempts. | Owner profile, OAuth, and candidate routes; callback adapter | `api/google_*.go`, `api/internal/googleauth/` |
| mail-access | Resolve a live Mail binding and execute the Gmail operation permitted by its current scope. | integration | No independent product records; reads connection and binding authority. | Authenticated service routes for Gmail read, send, and modify | `api/mail_binding_*.go`, `api/gmail_*.go` |

## Ownership Boundaries

- Credential Authority owns credential values, active versions, and version-bound deletion. Hub stores only opaque references and versions.
- Vrooli Mail owns mailbox product workflows, drafts, review, and send approval. Hub provides a scoped Gmail operation and does not approve Mail actions.
- Google owns consent, identity, and provider-side message outcomes. A lost response can leave delivery unknown.
- The OpenRouter resource owns its resource operations. It reads its active key from Credential Authority at use time; it does not read Hub connection records.

## Non-Domains

- `api/main.go` and route registration are composition.
- `api/internal/googleauth/flow/generated/` is generated verification support, not a second lifecycle owner.
- The CLI and generated Connect/protobuf code expose domain operations; they do not own connection policy or durable state.

## Cross-References

- [`../internal/SEAMS.md`](../internal/SEAMS.md) — cross-owner contracts and failure behavior
- [`../../README.md`](../../README.md) — operator workflows and CLI usage
- [`api/internal/googleauth/flow/flow.json`](../../api/internal/googleauth/flow/flow.json) — checked OAuth attempt lifecycle
