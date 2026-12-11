# EM↔BAS capture authentication owner checkpoint

**Destination:** Clear Settings' six BAS L0 `capture_unavailable` findings through the architect/ambition-approved service-capture contract.
**Operator stance:** “the portal is meant to be a successor and replacement to agent-inbox and app-monitor”.
**Owner:** /root/em_bas_capture_owner. Re-read `../PORTAL-COMPLETION-CHARTER.md` at every round start and after compaction.

## Accepted boundary
EM owns a narrow service principal and credential-authority token resolution, adding Bearer only to BAS `CaptureService.Capture`, fail-closed behavior and client/startup tests. BAS owns exact service identity/audience/signature/issuer/scope verification and bounded accountless admission on that endpoint only. Global execution capacity and ordinary BAS account/session/quota admission remain required. No `UserIdentity`, customer quota spoofing, generic accountless workflow or artifact access. Do not edit Portal predecessors, Agent Inbox or App Monitor.

The exact cross-owner extension and accepted ambition review are in `../LEDGER.md` (2026-11-22). Architect accepted implementation contract is recorded there. Current auth pattern is `api-core/servicetoken` backed by scenario-authenticator and operator credential authority.

## Current status
- EM and BAS implementations returned; one fresh hostile review accepted the auth contract in code pending operator credential issuance.
- EM changed paths: `scenarios/experience-manager/.vrooli/service-principals.json`; `api/internal/reconcile/bas_identity.go`, `bas_capturer.go`, and `reconcile_test.go`; `api/internal/checks/registry.go`; `api/handlers/validation/module.go`; `api/main.go`; `api/go.mod`; `api/go.sum`. In shared dirty files, auth changes are the identity declaration/client, capture-only bearer/redirect guard, validation dependency injection and targeted tests. Preserve concurrent unrelated diffs.
- EM proof reported: `go test ./...` from `scenarios/experience-manager/api` passed; assigned-path `git diff --check` passed. Tests cover missing/wrong identity before HTTP and bearer only on Capture, with artifact fetch unauthenticated.
- BAS changed paths: `scenarios/browser-automation-studio/api/automation/agentaccess/capture_service_auth.go` and `_test.go`; `api/handlers/capture/module.go`, `service.go`, `service_test.go`, `mocks_test.go`; `api/main.go`; `api/services/workflow/adhoc_execution.go` and `execution_admission_test.go`. BAS auth changes are isolated to Capture admission, service-only denies for existing capture history/artifact byte routes, and one workflow method guarded by the verified identity; preserve other shared dirty changes in these files.
- No credential has been issued or copied into this checkpoint.
- Agreed exact tuple: subject `experience-manager-bas-capture`, resource `browser-automation-studio`, audience `scenario-authenticator:browser-automation-studio`, sole scope `browser-automation-studio:capture`.
- `scenario-authenticator service-principals sync --apply` explicitly refuses to run inside an agent run; credential issuance is a human-only operator action. Dry-run will be used for proof and the missing credential will remain unknown unless an authorized operator provisions it.
- Credential-authority dry-run passed and reports the credential missing at `scenario-authenticator/service-principal/experience-manager-bas-capture/browser-automation-studio`; its apply command is operator-only. No live BAS capture or active L0 validation has been run.
- BAS returned with exact principal/audience/issuer/scope enforcement, max concurrency 2, 12 requests/minute and 64 KiB request-body limit. Service lane clears inherited user identity and entitlement; workflow execution retains the global slot while skipping customer quota only. The Capture-only token is rejected by history, artifact, screenshot and thumbnail reads.
- Fresh hostile auth review: ACCEPT, no material findings. Reviewed exact token validation, fail-before-execution, bounds, ordinary-user and global-capacity preservation, no general accountless workflow, no history/artifact reads, and credential secrecy. Coverage limit: artifact denies are tested at wrapper level rather than through each mounted route.
- Combined verification rerun: EM `go test ./...` passed; BAS `go test ./automation/agentaccess ./handlers/capture` passed; focused workflow tests (`TestOrdinaryAdhocCannotUseCaptureServiceAdmission`, `TestSystemCaptureUsesGlobalSlotWithoutCustomerIdentityOrQuota`, `TestExecuteWorkflowAPIRequiresConfiguredAdmissionBeforeCreatingExecution`) passed; scoped `git diff --check` passed.
- BAS `go test .` remains blocked by generated AI proto/API mismatch symbols in `handlers/ai_service` (`InferenceReceipt`, `AIInferenceReceipt`, `AIInferenceAppliedSettings`) and `handlers/vision_navigation` (`InferenceReceipt`, AI inference types). The capture packages and focused workflow tests pass independently.
- Required remaining gates: fresh hostile auth review; human credential-authority provisioning; six live captures and active EM validation to clear L0 before Settings promotion.

## Return record
Auth implementation and targeted tests returned; live capture proof remains unknown pending operator credential provisioning. Credential values and private URLs must never appear here.

## BAS full-build generated-symbol diagnosis

- Re-read `../PORTAL-COMPLETION-CHARTER.md` and this checkpoint before diagnosis.
- Owning read-only verifier `make -C packages/proto verify-committed-gen` completed with exit 0. It reported only cleanup of an orphaned proto verification staging directory. The first invocation was terminated (exit 143); the second completed successfully. `git status --short -- packages/proto/gen/go/browser-automation-studio/v1/ai` is empty.
- The BAS full API build mismatch is source/API contract drift, not stale generated code. `packages/proto/schemas/browser-automation-studio/v1/ai/ai.proto` defines `AnalyzeElementsResponse` at line 234 without `inference_receipt`, `AIAnalyzeElementsResponse` at line 273 without that field, and `NavigationStep` at line 460 without that field. The schema contains no `AIInferenceReceipt` or `AIInferenceAppliedSettings` messages. By contrast, the dirty BAS API sources reference these symbols in `scenarios/browser-automation-studio/api/handlers/ai_service/service.go:165,219,224,240` and `handlers/vision_navigation/connect_handler.go:415,435,439,448`.
- No proto source, generated output, or BAS AI handler was changed during this diagnosis. The auth-scoped BAS packages and workflow tests remain green as recorded above; the full BAS build blocker is outside the EM↔BAS capture-auth seam. Next route: the BAS API/proto contract owner should decide whether those receipt fields/types belong in the schema, then use the proto owner to regenerate; do not attribute the failure to auth or weaken auth package proof. Service-principal credential remains missing until the human ask is answered; no captures or L0 clearance are claimed.

