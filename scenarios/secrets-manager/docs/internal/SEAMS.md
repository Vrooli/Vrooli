# Implementation boundaries

## Responsibility zones

| Boundary | Where a change belongs | Proof |
|---|---|---|
| Incoming identity | `api/main.go`, `api/agent_identity_verifier.go` | Verify role, workspace and run. Reject cross-workspace calls. |
| Owner proof | `api/vault_proof.go`, `api/authorization_policy.go` | Check a fresh passphrase and reject replay after changing modes. |
| Job submission | `submitJob` in `api/job_handlers.go` | Exercise HTTP and Connect retries with the same place list. |
| Approval | `api/job_decision.go` | Interrupt the final grant insertion and check that no partial decision survives. |
| Browser or SSH use | `api/browser_actions.go`, `api/ssh_signers.go` | Change origin, document or principal and check denial. |
| Host inventory | `api/project_credentials.go` | Rotate an invented field through the shared client and confirm the UI receives only metadata. |
| Recovery | `api/recovery_activation.go` | Try an earlier capability after restoring the database. |

## Where to add functionality

Add transport fields to the owning protobuf schema and regenerate through the proto package. Keep HTTP and Connect adapters thin. Job identity, policy checks, expiry and audit belong in the shared domain path. Make a new UI action consume that path. Add a regression case covering denial as well as success.

## Interface boundaries

Project declarations resolve through the credential client. The scenario database uses the routed connection selected by lifecycle or desktop mode. Test fixtures must isolate both the database and any host provider. A test lease does not authorize changing production settings.
