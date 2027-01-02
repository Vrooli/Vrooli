package releases

import (
	"context"
	"encoding/json"
	"net/http"

	"deployment-manager/shared"
)

// StagingDispatchObserver reads the saved deployment and request at Scenario
// to Cloud. It must never submit, resume or cancel a deployment.
type StagingDispatchObserver interface {
	ConfirmStagingDispatchSettled(ctx context.Context, step *CloudStep, targetID, instanceID string) error
}

// A lost activation reply can conceal owner work. Require confirmation that
// this dispatch either never started or ended on the exact rented server.
func (h *Handler) settledDispatch(w http.ResponseWriter, ctx context.Context, decision *retirementDecision, saved *durableDeployRequest) bool {
	step := decision.step
	if step == nil || (decision.review == nil && !step.needsDispatchRead()) {
		return true
	}
	observer, ok := h.orch.(StagingDispatchObserver)
	if !ok {
		shared.JSONError(w, "Scenario to Cloud is unavailable. Check the original deployment before importing retirement.", http.StatusServiceUnavailable)
		return false
	}
	if err := observer.ConfirmStagingDispatchSettled(ctx, step, saved.CloudTargetID, saved.CloudComputeManagerInstanceID); err != nil {
		shared.JSONError(w, "Scenario to Cloud couldn’t rule out an active operation on this server. Check the deployment and its request key before importing retirement.", http.StatusConflict)
		return false
	}
	return true
}

func (step *CloudStep) needsDispatchRead() bool {
	switch step.State {
	case "intent", "deployment_ready", "operation_admitted", "recovery_decision_required":
		return true
	}
	return false
}

func (step *CloudStep) terminalDeployment(op *Operation) bool {
	if !step.matchesDispatch(op) || !step.noOwnerRecovery() {
		return false
	}
	if step.State == "recovery_decision_required" {
		// directFailure verifies identity, health and the failed journey.
		return op.ActiveStage == "orchestrate" && step.PublicationClosure == nil
	}
	if !step.noRecoveryStarted() {
		return false
	}
	switch step.State {
	case "intent", "deployment_ready", "operation_admitted", "cancelled", "failed", "failed_recovery":
		return op.ActiveStage == "orchestrate" && step.precedesVerification()
	case "closed_direct", "closed_unverified":
		return op.ActiveStage == "closed-unapproved" && step.PublicationClosure != nil
	}
	return false
}

func (step *CloudStep) matchesDispatch(op *Operation) bool {
	if step == nil || step.OperationID != op.ID || step.RequestKey != "dm-cloud:"+op.ID || step.RequestDigest == "" {
		return false
	}
	switch step.State {
	case "intent":
		return step.DeploymentID == "" && step.OwnerOperationID == ""
	case "deployment_ready":
		return step.DeploymentID != "" && step.OwnerOperationID == ""
	}
	return step.DeploymentID != "" && step.OwnerOperationID != ""
}

func (step *CloudStep) precedesVerification() bool {
	return len(step.Receipt) == 0 && len(step.VerificationReceipt) == 0 && step.VerificationState == "" &&
		step.TargetVerificationState == "" && step.PublicationClosure == nil && len(step.TargetVerificationReceipt) == 0
}

// A failed release retains its original standing even after its server goes
// away. Its durable receipt closes all paths that could act on that server.
func (op *Operation) retirementRecorded() bool {
	if op.CloudTeardownReceipt != nil {
		return true
	}
	var d durableDeployRequest
	return json.Unmarshal(op.RequestSnapshot, &d) == nil && (d.CloudTeardownReceipt != nil || len(d.CloudRetirementObservation) > 0)
}
