package releases

import (
	"context"
	"net/http"
	"strings"
	"time"

	"deployment-manager/shared"

	"github.com/gorilla/mux"
)

// ResumeCloudOperation reattaches one interrupted release to its existing
// Scenario-to-Cloud request key. It refuses once the pipeline marked any
// downstream publication step as started.
func (h *Handler) ResumeCloudOperation(w http.ResponseWriter, r *http.Request) {
	if !h.requireExecutionAuthorization(w, r) {
		return
	}
	operationID := strings.TrimSpace(mux.Vars(r)["operation_id"])
	operation := h.resumableOperation(w, r, operationID)
	if operation == nil {
		return
	}
	request, err := deployRequestFromSnapshot(operation.RequestSnapshot, h.releaseAuthorizationCheck(operation.ReleaseID))
	if err != nil || request.ReleaseID != operation.ReleaseID || request.ProfileID != operation.ProfileID || len(request.CloudManifest) == 0 {
		shared.JSONError(w, "durable release request does not match a resumable cloud operation", http.StatusConflict)
		return
	}
	acquireResume := operation.resumesAcquisition(request)
	cloudSteps, _ := h.repo.(CloudStepRepository)
	if !acquireResume && !canResumeStep(w, r, cloudSteps, operationID) {
		return
	}
	if !h.authorizeResume(w, r, operation) {
		return
	}
	h.resumeUnderLease(w, r, operationID, operation, request, acquireResume, cloudSteps)
}

func (h *Handler) resumableOperation(w http.ResponseWriter, r *http.Request, operationID string) *Operation {
	operation, err := h.repo.GetOperation(r.Context(), operationID)
	if err != nil || operation == nil {
		shared.JSONError(w, "release operation was not found", http.StatusNotFound)
		return nil
	}
	if operation.Status != OperationFailed && operation.Status != OperationAmbiguous {
		shared.JSONError(w, "only failed or ambiguous release operations can resume the cloud step", http.StatusConflict)
		return nil
	}
	if operation.ID != operationIDForRelease(operation.ReleaseID) {
		shared.JSONError(w, "release operation identity is not canonical", http.StatusConflict)
		return nil
	}
	return operation
}

func (operation *Operation) resumesAcquisition(request DeployRequest) bool {
	if !request.CloudAcquireCompute {
		return false
	}
	acquireResume := operation.Status == OperationAmbiguous && (operation.ActiveStage == "acquire-reconcile" || operation.ActiveStage == "awaiting_enrollment" || operation.ActiveStage == "enrolling" || operation.ActiveStage == "enrollment-reconcile")
	if operation.Status == OperationFailed && request.CloudComputeManagerInstanceID != "" && operation.ActiveStage == "cloud_admission" {
		acquireResume = true
	}
	return acquireResume
}

func canResumeStep(w http.ResponseWriter, r *http.Request, cloudSteps CloudStepRepository, operationID string) bool {
	if cloudSteps == nil {
		shared.JSONError(w, "durable cloud-step storage is unavailable", http.StatusServiceUnavailable)
		return false
	}
	step, err := cloudSteps.GetCloudStep(r.Context(), operationID)
	if err != nil || step == nil {
		shared.JSONError(w, "durable cloud-step standing is unavailable", http.StatusServiceUnavailable)
		return false
	}
	resumeTargetVerification := step.State == "verification_passed" && step.VerificationState == "passed" && (step.TargetVerificationState == "pending" || step.TargetVerificationState == "ambiguous")
	if !ResumableCloudStepState(step.State) && !resumeTargetVerification {
		shared.JSONError(w, "cloud step has advanced beyond the safe resume boundary; reconcile the release with its owner", http.StatusConflict)
		return false
	}
	return true
}

func (h *Handler) authorizeResume(w http.ResponseWriter, r *http.Request, operation *Operation) bool {
	release, err := h.repo.Get(r.Context(), operation.ReleaseID)
	if err != nil || release == nil || (release.Status != StatusFailed && release.Status != StatusAmbiguous) {
		shared.JSONError(w, "release is not in a resumable cloud-step state", http.StatusConflict)
		return false
	}
	if err := h.releaseAuthorizationCheck(operation.ReleaseID)(r.Context()); err != nil {
		shared.JSONError(w, "current release authorization no longer permits this cloud operation", http.StatusPreconditionFailed)
		return false
	}
	return true
}

func (h *Handler) claimCloudOperation(w http.ResponseWriter, r *http.Request, operationID string, duration time.Duration, conflict string) (context.Context, FencedOperationRepository, *OperationLease) {
	fenced, ok := h.repo.(FencedOperationRepository)
	if !ok {
		shared.JSONError(w, "fenced release-operation ownership is unavailable", http.StatusServiceUnavailable)
		return nil, nil, nil
	}
	leaseCtx := context.WithoutCancel(r.Context())
	lease, acquired, err := fenced.AcquireOperationLease(leaseCtx, operationID, newOperationWorkerID(), duration)
	if err != nil {
		shared.JSONError(w, "could not acquire release-operation ownership", http.StatusServiceUnavailable)
		return nil, nil, nil
	}
	if !acquired {
		shared.JSONError(w, conflict, http.StatusConflict)
		return nil, nil, nil
	}
	leaseCtx = WithOperationLease(leaseCtx, operationID, lease.Owner, lease.Fence)
	return leaseCtx, fenced, lease
}

func (h *Handler) resumeUnderLease(w http.ResponseWriter, r *http.Request, operationID string, operation *Operation, request DeployRequest, acquireResume bool, cloudSteps CloudStepRepository) {
	leaseCtx, fenced, lease := h.claimCloudOperation(w, r, operationID, operationLeaseDuration, "another release worker still owns this operation; retry after its lease expires")
	if lease == nil {
		return
	}
	if err := h.repo.UpdateStatus(leaseCtx, operation.ReleaseID, StatusPending); err != nil {
		_ = fenced.ReleaseOperationLease(context.WithoutCancel(leaseCtx), lease)
		shared.JSONError(w, "could not prepare release for cloud-step resume", http.StatusServiceUnavailable)
		return
	}
	resumeStage, resumeMessage := "reconcile-cloud", "resuming the persisted Scenario-to-Cloud operation"
	if acquireResume {
		resumeStage, resumeMessage = operation.ActiveStage, "reconciling the persisted Compute Manager acquisition and enrollment keys"
	}
	if err := fenced.UpdateOperationFenced(leaseCtx, lease, OperationRunning, resumeStage, resumeMessage); err != nil {
		_ = h.repo.UpdateStatus(context.WithoutCancel(leaseCtx), operation.ReleaseID, StatusAmbiguous)
		_ = fenced.ReleaseOperationLease(context.WithoutCancel(leaseCtx), lease)
		shared.JSONError(w, "could not record cloud-step resume", http.StatusServiceUnavailable)
		return
	}
	go h.executeReleaseWithLease(leaseCtx, operationID, operation.ReleaseID, request.ReadinessReviewKey, request, lease)
	standing, err := h.repo.GetOperation(r.Context(), operationID)
	if err != nil || standing == nil {
		shared.JSONError(w, "cloud operation resumed but its standing could not be read", http.StatusServiceUnavailable)
		return
	}
	hydrateOperationCloudComputeRefs(standing)
	if cloudSteps != nil {
		standing.CloudStep, _ = cloudSteps.GetCloudStep(r.Context(), operationID)
	}
	shared.JSONSuccess(w, standing, http.StatusAccepted)
}

// ResumeCloudVerification re-reads health for the exact persisted deployment
// receipt. It deliberately does not call the full release orchestrator path.
func (h *Handler) ResumeCloudVerification(w http.ResponseWriter, r *http.Request) {
	if !h.requireExecutionAuthorization(w, r) {
		return
	}
	operationID := strings.TrimSpace(mux.Vars(r)["operation_id"])
	operation := h.verifiableOperation(w, r, operationID)
	if operation == nil {
		return
	}
	request, err := deployRequestFromSnapshot(operation.RequestSnapshot, h.releaseAuthorizationCheck(operation.ReleaseID))
	if err != nil || request.ReleaseID != operation.ReleaseID || request.ProfileID != operation.ProfileID || len(request.CloudManifest) == 0 {
		shared.JSONError(w, "durable release request does not match a cloud verification operation", http.StatusConflict)
		return
	}
	request.OperationID = operationID
	if !h.hasVerificationStep(w, r, operationID) {
		return
	}
	if err := h.releaseAuthorizationCheck(operation.ReleaseID)(r.Context()); err != nil {
		shared.JSONError(w, "current release authorization no longer permits verification", http.StatusPreconditionFailed)
		return
	}
	h.resumeVerificationUnderLease(w, r, operationID, request)
}

func (h *Handler) verifiableOperation(w http.ResponseWriter, r *http.Request, operationID string) *Operation {
	operation, err := h.repo.GetOperation(r.Context(), operationID)
	if err != nil || operation == nil {
		shared.JSONError(w, "release operation was not found", http.StatusNotFound)
		return nil
	}
	if operation.ID != operationIDForRelease(operation.ReleaseID) {
		shared.JSONError(w, "release operation identity is not canonical", http.StatusConflict)
		return nil
	}
	if operation.Status != OperationFailed && operation.Status != OperationAmbiguous && operation.Status != OperationComplete && operation.Status != OperationRunning {
		shared.JSONError(w, "release operation is not eligible for read-only cloud verification", http.StatusConflict)
		return nil
	}
	return operation
}

func (h *Handler) hasVerificationStep(w http.ResponseWriter, r *http.Request, operationID string) bool {
	cloudSteps, ok := h.repo.(CloudStepRepository)
	if !ok {
		shared.JSONError(w, "durable cloud-step storage is unavailable", http.StatusServiceUnavailable)
		return false
	}
	step, err := cloudSteps.GetCloudStep(r.Context(), operationID)
	if err != nil || !step.verifiable(operationID) {
		shared.JSONError(w, "persisted deployment identity is unavailable for verification", http.StatusConflict)
		return false
	}
	switch step.State {
	case "downstream_started", "verification_pending", "verification_ambiguous", "verification_passed", "recovery_decision_required":
	default:
		shared.JSONError(w, "cloud deployment has not crossed the verification boundary", http.StatusConflict)
		return false
	}
	return true
}

func (step *CloudStep) verifiable(operationID string) bool {
	return step != nil && step.OperationID == operationID && step.RequestKey == "dm-cloud:"+operationID && step.RequestDigest != "" && step.DeploymentID != "" && len(step.Receipt) > 0
}

func (h *Handler) resumeVerificationUnderLease(w http.ResponseWriter, r *http.Request, operationID string, request DeployRequest) {
	leaseCtx, fenced, lease := h.claimCloudOperation(w, r, operationID, operationLeaseDuration, "another release worker still owns this operation; retry after its lease expires")
	if lease == nil {
		return
	}
	resumer, ok := h.orch.(CloudVerificationResumer)
	if !ok {
		_ = fenced.ReleaseOperationLease(context.WithoutCancel(leaseCtx), lease)
		shared.JSONError(w, "read-only cloud verification is unavailable", http.StatusServiceUnavailable)
		return
	}
	step, err := resumer.ResumeCloudVerification(leaseCtx, request)
	releaseErr := fenced.ReleaseOperationLease(context.WithoutCancel(leaseCtx), lease)
	if err != nil {
		shared.JSONError(w, "cloud verification could not be resumed safely: "+err.Error(), http.StatusConflict)
		return
	}
	if releaseErr != nil {
		shared.JSONError(w, "verification result persisted but operation ownership could not be released", http.StatusServiceUnavailable)
		return
	}
	standing, err := h.repo.GetOperation(r.Context(), operationID)
	if err != nil || standing == nil {
		shared.JSONError(w, "verification completed but operation standing could not be read", http.StatusServiceUnavailable)
		return
	}
	standing.CloudStep = step
	hydrateOperationCloudComputeRefs(standing)
	shared.JSONOK(w, standing)
}
