# Domains — Integration Hub

This is the canonical map of Integration Hub's product responsibilities.
Update it when a capability, owner, or source boundary changes.

## Domain Inventory

| Domain | Responsibility | Primary Archetype | Owns Data | Surfaces | Source Paths |
|---|---|---|---|---|---|
| connections | Manage verified-owner provider connections, their status, bindings, and idempotent requests. | workflow | Connection metadata and binding references; never credential values. | Connect `ConnectionService`, owner connection routes, CLI | `api/hub.go`, `api/hub_test.go`, `api/key_lifecycle_test.go`, `api/credential_authority_store.go`, `api/credential_authority_store_test.go`, `api/provider_account_resolver.go`, `api/provider_account_resolver_test.go`, `api/provider_check.go`, `api/provider_check_test.go`, `api/bound_search.go`, `api/bound_search_test.go`, `connectors/` |
| google-oauth | Verify Google identity and consent, stage owner-bound candidates, and claim OAuth attempts once. | workflow | Client profile metadata, candidate metadata, and persisted authorization attempts. | Owner profile, OAuth, and candidate routes; callback adapter | `api/google_candidate.go`, `api/google_candidate_test.go`, `api/google_candidate_fixture_test.go`, `api/google_candidate_list.go`, `api/google_candidate_list_test.go`, `api/google_credentials.go`, `api/google_credentials_test.go`, `api/google_delete.go`, `api/google_delete_test.go`, `api/google_oauth.go`, `api/google_oauth_test.go`, `api/google_profiles.go`, `api/google_profiles_test.go`, `api/google_selection.go`, `api/google_selection_test.go`, `api/google_binding_test.go`, `api/internal/googleauth/` |
| mail-access | Resolve a live Mail binding and execute the Gmail operation permitted by its current scope. | integration | No independent product records; reads connection and binding authority. | Authenticated service routes for Gmail read, send, and modify | `api/mail_binding_resolver.go`, `api/mail_binding_resolver_test.go`, `api/mail_binding_policy.go`, `api/mail_binding_policy_test.go`, `api/gmail_boundary.go`, `api/gmail_read_proxy.go`, `api/gmail_read_proxy_test.go`, `api/gmail_send_proxy.go`, `api/gmail_send_proxy_test.go`, `api/gmail_modify_proxy.go`, `api/gmail_modify_proxy_test.go`, `api/mail_hub_journey_test.go` |
| integration-health | Discover built-in MCP tools, inspect local protocol and call receipts, and check enabled public MCP endpoints. | workflow | Local MCP receipts and bounded owner-scoped public MCP check receipts. | MCP checks route; task-first CLI search, status, and refresh commands | `api/mcp_checks.go`, `api/mcp_checks_test.go`, `cli/find.go`, `cli/find_test.go`, `cli/mcp.go`, `cli/mcp_test.go`, `cli/status.go`, `cli/status_test.go`, `cli/public_refresh.go` |

## Ownership Boundaries

- Credential Authority owns credential values, active versions, and version-bound deletion. Hub stores only opaque references and versions.
- Vrooli Mail owns mailbox product workflows, drafts, review, and send approval. Hub provides a scoped Gmail operation and does not approve Mail actions.
- Google owns consent, identity, and provider-side message outcomes. A lost response can leave delivery unknown.
- The OpenRouter resource owns its resource operations. It reads its active key from Credential Authority at use time; it does not read Hub connection records.

## Non-Domains

- `api/main.go` and route registration are composition.
- `api/internal/googleauth/` is the implementation package for `google-oauth`; its package name is not a separate product domain.
- `api/internal/googleauth/flow/generated/` is generated verification support, not a second lifecycle owner.
- The CLI and generated Connect/protobuf code expose domain operations; they do not own connection policy or durable state.

## Cross-References

- [`../internal/SEAMS.md`](../internal/SEAMS.md) — cross-owner contracts and failure behavior
- [`../../README.md`](../../README.md) — operator workflows and CLI usage
- [`api/internal/googleauth/flow/flow.json`](../../api/internal/googleauth/flow/flow.json) — checked OAuth attempt lifecycle
