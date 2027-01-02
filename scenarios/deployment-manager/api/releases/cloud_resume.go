package releases

import (
	"context"
	"errors"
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
	if err != nil || request.ReleaseID != operation.ReleaseID || request.ProfileID != operation.ProfileID || !request.HasCloudTarget() {
		shared.JSONError(w, "durable release request does not match a resumable cloud operation", http.StatusConflict)
		return
	}
	acquireResume := operation.resumesAcquisition(request)
	cloudSteps, _ := h.repo.(CloudStepRepository)
	if !operation.canResumeStep(w, r, cloudSteps, acquireResume) {
		return
	}
	if !h.authorizeResume(w, r, operation) || !h.checkedUnsentOrder(w, r, operation, request) {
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
	if operation.ActiveStage == reservationEnded {
		shared.JSONError(w, "This rental ended before deployment. Import the retirement receipt to close the order.", http.StatusConflict)
		return nil
	}
	if operation.retirementRecorded() {
		shared.JSONError(w, "This server has a retirement record. Check its receipt before preparing another deployment.", http.StatusConflict)
		return nil
	}
	return operation
}

func (operation *Operation) resumesAcquisition(request DeployRequest) bool {
	if !request.CloudAcquireCompute {
		return false
	}
	if operation.unsentOrder() || (operation.Status == OperationFailed && operation.ActiveStage == "acquire-blocked") {
		return request.CloudComputeManagerInstanceID == "" && request.CloudAcquireReceipt == nil
	}
	if operation.Status == OperationAmbiguous {
		switch operation.ActiveStage {
		case reservationConfirmed, "acquire-reconcile", "awaiting_enrollment", "enrolling", "enrollment-reconcile":
			return true
		}
	}
	return operation.Status == OperationFailed && request.CloudComputeManagerInstanceID != "" && operation.ActiveStage == "cloud_admission"
}

func (operation *Operation) canResumeStep(w http.ResponseWriter, r *http.Request, cloudSteps CloudStepRepository, acquireResume bool) bool {
	if cloudSteps == nil {
		shared.JSONError(w, "durable cloud-step storage is unavailable", http.StatusServiceUnavailable)
		return false
	}
	step, err := cloudSteps.GetCloudStep(r.Context(), operation.ID)
	if err == nil && step == nil {
		if operation.ActiveStage == deploymentUnsent {
			shared.JSONError(w, "Deployment was stopped before dispatch. Check the reserved server and cancel the unused order before preparing a new deployment.", http.StatusConflict)
			return false
		}
		if acquireResume {
			return true
		}
	}
	if err != nil || step == nil {
		shared.JSONError(w, "durable cloud-step standing is unavailable", http.StatusServiceUnavailable)
		return false
	}
	if !step.canResumeFor(operation.ID) {
		shared.JSONError(w, "This cloud step cannot resume safely. Check the saved operation in Scenario to Cloud.", http.StatusConflict)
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
	// Another worker could have reached a customer journey or recovery
	// decision since the initial checks. Never replay deployment after it.
	if !h.retryStillCurrent(w, leaseCtx, operation) {
		_ = fenced.ReleaseOperationLease(leaseCtx, lease)
		return
	}
	if !operation.canResumeStep(w, r.WithContext(leaseCtx), cloudSteps, acquireResume) {
		_ = fenced.ReleaseOperationLease(leaseCtx, lease)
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

// ResumeCloudVerification continues interrupted release checks. This can
// observe an existing receipt after approval lapses. Starting new work or
// promoting a result always requires the original approval.
func (h *Handler) ResumeCloudVerification(w http.ResponseWriter, r *http.Request) {
	if !h.requireExecutionAuthorization(w, r) {
		return
	}
	operationID := strings.TrimSpace(mux.Vars(r)["operation_id"])
	if h.verifiableOperation(w, r, operationID) == nil {
		return
	}
	leaseCtx, fenced, lease := h.claimCloudOperation(w, r, operationID, operationLeaseDuration, "another release worker still owns this operation; retry after its lease expires")
	if lease == nil {
		return
	}
	if renewer, ok := h.repo.(OperationLeaseRenewer); ok {
		var stop func()
		leaseCtx, stop = maintainOperationLease(leaseCtx, renewer, lease)
		defer stop()
	}
	// Reload after acquiring the lease. A competing request may already
	// have saved a terminal result while this request waited for ownership.
	ok := h.resumeVerificationUnderLease(w, r.WithContext(leaseCtx), operationID, lease)
	releaseErr := fenced.ReleaseOperationLease(context.WithoutCancel(leaseCtx), lease)
	if !ok {
		return
	}
	if releaseErr != nil {
		shared.JSONError(w, "verification persisted but operation ownership could not be released", http.StatusServiceUnavailable)
		return
	}
	h.writeOperationStanding(w, r, operationID)
}

func (h *Handler) verifiableOperation(w http.ResponseWriter, r *http.Request, operationID string) *Operation {
	operation, err := h.repo.GetOperation(r.Context(), operationID)
	if err != nil || operation == nil {
		shared.JSONError(w, "release operation was not found", http.StatusNotFound)
		return nil
	}
	if operation.ID != operationID || operation.ID != operationIDForRelease(operation.ReleaseID) {
		shared.JSONError(w, "release operation identity is not canonical", http.StatusConflict)
		return nil
	}
	if operation.retirementRecorded() {
		shared.JSONError(w, "Verification cannot resume on a server with a retirement record.", http.StatusConflict)
		return nil
	}
	if operation.Status != OperationFailed && operation.Status != OperationAmbiguous && operation.Status != OperationRunning {
		shared.JSONError(w, "only interrupted cloud verification can resume", http.StatusConflict)
		return nil
	}
	return operation
}

func (h *Handler) verificationRequest(w http.ResponseWriter, operation *Operation) (DeployRequest, bool) {
	request, err := deployRequestFromSnapshot(operation.RequestSnapshot, h.releaseAuthorizationCheck(operation.ReleaseID))
	if err != nil || request.ReleaseID != operation.ReleaseID || request.ProfileID != operation.ProfileID || !request.HasCloudTarget() {
		shared.JSONError(w, "durable release request does not match a cloud verification operation", http.StatusConflict)
		return DeployRequest{}, false
	}
	request.OperationID = operation.ID
	return request, true
}

func (h *Handler) resumeVerificationUnderLease(w http.ResponseWriter, r *http.Request, operationID string, lease *OperationLease) bool {
	operation := h.verifiableOperation(w, r, operationID)
	if operation == nil {
		return false
	}
	request, ok := h.verificationRequest(w, operation)
	if !ok {
		return false
	}
	cloudSteps, ok := h.repo.(CloudStepRepository)
	resumer, configured := h.orch.(CloudVerificationResumer)
	if !ok || !configured {
		shared.JSONError(w, "cloud verification or durable storage is unavailable", http.StatusServiceUnavailable)
		return false
	}
	step := h.interruptedVerification(w, r, cloudSteps, operation, request)
	if step == nil {
		return false
	}
	if err := request.AuthorizationCheck(r.Context()); err != nil {
		return h.reconcileInterruptedJourney(w, r, operation, request, step, lease)
	}
	var err error
	if request.StandaloneCloud() {
		x := releaseExecution{h, &request, lease, request.ReleaseID, request.ReadinessReviewKey}
		err = x.resumeStandaloneVerification(r.Context(), operation, step, resumer, cloudSteps)
	} else {
		_, err = resumer.ResumeCloudVerification(r.Context(), request)
	}
	if err != nil {
		shared.JSONError(w, "cloud verification could not be resumed safely: "+err.Error(), http.StatusConflict)
		return false
	}
	return true
}

func (h *Handler) interruptedVerification(w http.ResponseWriter, r *http.Request, cloudSteps CloudStepRepository, operation *Operation, request DeployRequest) *CloudStep {
	step, err := cloudSteps.GetCloudStep(r.Context(), operation.ID)
	if err != nil || !step.verifiable(operation.ID) {
		shared.JSONError(w, "persisted deployment identity is unavailable for verification", http.StatusConflict)
		return nil
	}
	if !step.hasInterruptedChecks(request, operation.Status) {
		shared.JSONError(w, "this deployment has no interrupted verification to resume", http.StatusConflict)
		return nil
	}
	return step
}

func (step *CloudStep) hasInterruptedChecks(request DeployRequest, status string) bool {
	return step.CanResumeVerification() || step.unfinishedPublication(request, status)
}

func (step *CloudStep) verifiable(operationID string) bool {
	return step != nil && step.OperationID == operationID && step.RequestKey == "dm-cloud:"+operationID && step.RequestDigest != "" && step.DeploymentID != "" && len(step.Receipt) > 0
}

// CanResumeVerification is checked again under the lease. A finished check
// must never turn into a retry or replace the evidence that bound recovery.
func (step *CloudStep) CanResumeVerification() bool {
	if step == nil || step.VerificationState == "failed" || step.RecoveryState != "" {
		return false
	}
	switch step.State {
	case "downstream_started", "verification_pending", "verification_ambiguous":
		return step.VerificationState != "passed"
	case "verification_passed":
		return step.VerificationState == "passed" && (step.TargetVerificationState == "" || step.TargetVerificationState == "pending" || step.TargetVerificationState == "ambiguous" || step.TargetVerificationState == JourneyNotStarted)
	}
	return false
}

// CloudObservationTarget resolves a settled operation without restoring an
// execution hook. The original review binds the snapshot to the release.
// Observing the service does not depend on eligibility for another deployment.
func CloudObservationTarget(ctx context.Context, repo Repository, operationID string) (DeployRequest, *CloudStep, error) {
	steps, ok := repo.(CloudStepRepository)
	if !ok {
		return DeployRequest{}, nil, errors.New("durable cloud-step storage is unavailable")
	}
	op, err := settledCloudOperation(ctx, repo, operationID)
	if err != nil {
		return DeployRequest{}, nil, err
	}
	req, err := op.cloudObservationRequest()
	if err != nil {
		return DeployRequest{}, nil, err
	}
	step, err := steps.GetCloudStep(ctx, operationID)
	if err != nil || !step.verifiable(operationID) {
		return DeployRequest{}, nil, errors.New("saved cloud deployment identity is unavailable")
	}
	switch step.State {
	case "downstream_started", "verification_passed", "recovery_decision_required", "closed_unverified", "closed_direct":
	default:
		return DeployRequest{}, nil, errors.New("the deployment has no settled service check")
	}
	release, err := repo.Get(ctx, op.ReleaseID)
	if err != nil || !req.matchesObservedRelease(release, step) {
		return DeployRequest{}, nil, errors.New("deployment and review do not match the saved release")
	}
	return req, step, nil
}

func settledCloudOperation(ctx context.Context, repo Repository, operationID string) (*Operation, error) {
	op, err := repo.GetOperation(ctx, operationID)
	if err != nil || op == nil || op.ID != operationID || op.ID != operationIDForRelease(op.ReleaseID) {
		return nil, errors.New("canonical release operation was not found")
	}
	if op.Status != OperationComplete && op.Status != OperationFailed && op.Status != OperationAmbiguous {
		return nil, errors.New("wait for the release operation to finish before checking service health")
	}
	return op, nil
}

func (op *Operation) cloudObservationRequest() (DeployRequest, error) {
	req, err := deployRequestFromSnapshot(op.RequestSnapshot, nil)
	if err != nil || !req.HasCloudTarget() || req.ReleaseID != op.ReleaseID || req.ProfileID == "" || req.ProfileID != op.ProfileID {
		return DeployRequest{}, errors.New("saved request does not match the cloud operation")
	}
	req.OperationID = op.ID
	return req, nil
}

func (req DeployRequest) matchesObservedRelease(release *Release, step *CloudStep) bool {
	return release != nil && release.DeploymentID == step.DeploymentID && req.matchesReleaseSnapshot(release)
}
