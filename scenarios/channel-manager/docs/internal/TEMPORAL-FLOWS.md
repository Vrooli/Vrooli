# Temporal Flows

## Flow Index

| Flow ID | Domain | Risk | Model Status | Source of Truth | Tests | Remaining Gaps |
|---|---|---|---|---|---|---|
| `channelmanager.action-lifecycle.api` | channelmanager | High | Level 5 checked formal model | `api/internal/channelmanager/flow/flow.json` and generated transition table | `api/internal/channelmanager/flow` plus formal verifier | Browser completion still requires operator verification. |
| `channelmanager.activity-ledger` | channelmanager | High | Level 3 trace-backed event projection | `api/internal/channelmanager/ledger.go` | `api/internal/channelmanager/service_test.go::TestActivityLedgerPreservesProvenanceAndRedactsSensitiveReferences` | Add a declarative ledger-event spec when event types materially expand. |
| Workspace saves | channelmanager | High | Serialized writes with conditional commit | `ui/src/v7/workspace.js` and `api/internal/channelmanager/workspace.go` | `ui/src/v7/workspace.test.js` and `api/handlers/channelmanager/workspace_test.go` | Resolve conflicts against the saved version before retrying. |
| Attribution receipts | channelmanager | High | Append-only source facts | `api/internal/channelmanager/results.go` | `api/handlers/channelmanager/results_test.go` | External checkout verification remains with its owner. |

## Audit Notes

- 2026-07-29: The account timeline is an append-only evidence stream, not a second action scheduler. `browser.dispatched` and `action.completed` are distinct events so an operator can distinguish browser execution from manual verification. Actions retain the formally checked lifecycle as their mutable projection.
- 2026-07-29: The ledger redacts credential-, cookie-, password-, and token-shaped details and artifact references before storage and presentation. Browser session material remains Device Control-owned protected state.
