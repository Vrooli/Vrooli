package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

func (release *Release) reviewRequest() StartRequest {
	return StartRequest{Channel: release.Channel, Platforms: releasePlatforms(release),
		GitCommitHash: release.GitCommitHash, ArtifactDigest: release.ArtifactDigest,
		CandidateID: release.CandidateID, DestinationRevisionID: release.DestinationRevisionID,
		AuthorizationEpoch: release.AuthorizationEpoch, ReadinessReviewKey: release.ReadinessReviewKey}
}

func (h *Handler) releaseAuthorizationCheck(releaseID string) func(context.Context) error {
	return func(ctx context.Context) error {
		release, err := h.repo.Get(ctx, releaseID)
		if err != nil || release == nil {
			return fmt.Errorf("release snapshot is unavailable")
		}
		body := release.reviewRequest()
		if h.readiness != nil {
			approval, lookupErr := h.readiness(ctx, release.ReadinessReviewKey)
			if lookupErr != nil || approval == nil || !approval.approved() || !approval.matchesRelease(release.ProfileID, body) || !approval.matchesBinding(body) {
				return fmt.Errorf("approved readiness is no longer current for the release")
			}
		}
		if h.identity != nil {
			return h.validateDurableIdentity(ctx, body, release.Channel, body.Platforms)
		}
		return nil
	}
}

func (h *Handler) executeRelease(ctx context.Context, operationID, releaseID, readinessReviewKey string, request DeployRequest) {
	request.OperationID = operationID
	leaseCtx := context.WithoutCancel(ctx)
	var lease *OperationLease
	if fenced, ok := h.repo.(FencedOperationRepository); ok {
		acquired, acquiredOK, err := fenced.AcquireOperationLease(leaseCtx, operationID, newOperationWorkerID(), operationLeaseDuration)
		if err != nil || !acquiredOK {
			return
		}
		lease = acquired
		leaseCtx = WithOperationLease(leaseCtx, operationID, lease.Owner, lease.Fence)
	}
	h.executeReleaseWithLease(leaseCtx, operationID, releaseID, readinessReviewKey, request, lease)
}

func (h *Handler) executeReleaseWithLease(leaseCtx context.Context, operationID, releaseID, readinessReviewKey string, request DeployRequest, lease *OperationLease) {
	request.OperationID = operationID
	if lease != nil {
		if renewer, ok := h.repo.(OperationLeaseRenewer); ok {
			var stop func()
			leaseCtx, stop = maintainOperationLease(leaseCtx, renewer, lease)
			defer stop()
		}
		leaseCtx = WithOperationLease(leaseCtx, operationID, lease.Owner, lease.Fence)
		if fenced, ok := h.repo.(FencedOperationRepository); ok {
			defer func() {
				if err := fenced.ReleaseOperationLease(context.WithoutCancel(leaseCtx), lease); err != nil && h.log != nil {
					h.log("error", map[string]interface{}{"msg": "release operation lease release failed", "operation_id": operationID, "error": err.Error()})
				}
			}()
		}
	}

	x := releaseExecution{h, &request, lease, releaseID, readinessReviewKey}
	x.run(leaseCtx)
}

// A single fenced run carries its progressively enriched request through each owner call.
type releaseExecution struct {
	*Handler
	*DeployRequest
	lease                         *OperationLease
	releaseID, readinessReviewKey string
}

func (x *releaseExecution) running(ctx context.Context, stage, message string) error {
	return x.updateOperation(ctx, x.OperationID, x.lease, OperationRunning, stage, message)
}

func (x *releaseExecution) recordOutcome(ctx context.Context, releaseStatus, operationStatus, stage, message string) {
	x.persistExecutionOutcome(ctx, x.OperationID, x.releaseID, x.lease, releaseStatus, operationStatus, stage, message)
}

func (x *releaseExecution) acquire(ctx context.Context) bool {
	if err := validateCloudAcquirePlan(x.CloudAcquirePlan, x.ProfileID, x.CloudAcquireRegion, x.CloudAcquireIdempotencyKey, x.CloudSpendQuoteIdempotencyKey); err != nil {
		x.recordOutcome(ctx, StatusFailed, OperationFailed, "acquire-blocked", err.Error())
		return false
	}
	mayOrder, err := x.acquisitionAccess(ctx)
	if err != nil {
		x.logExecutionPersistenceFailure(x.OperationID, x.releaseID, "check saved staging order", err)
		return false
	}
	plan := x.CloudAcquirePlan
	if err := x.running(ctx, "acquire", "Requesting the approved compute profile through Compute Manager"); err != nil {
		x.logExecutionPersistenceFailure(x.OperationID, x.releaseID, "mark compute acquisition", err)
		return false
	}
	if x.cloudComputeAcquirer == nil {
		x.acquisitionFailure(ctx, ErrCloudAcquireUnsent, mayOrder)
		return false
	}
	auth := ComputeAuthorization(x.AuthorizationCheck)
	if err := auth.Check(ctx); err != nil {
		x.acquisitionFailure(ctx, err, mayOrder)
		return false
	}
	order := plan.ownerRequest()
	order.AuthorizationCheck, order.ReceiptExpected = auth, !mayOrder || x.CloudAcquireReceipt != nil
	acquired, acquireErr := x.cloudComputeAcquirer.AcquireCloudCompute(ctx, order)
	if acquireErr != nil {
		x.acquisitionFailure(ctx, acquireErr, mayOrder)
		return false
	}
	return x.bindAcquisition(ctx, acquired)
}

func (x *releaseExecution) acquisitionFailure(ctx context.Context, err error, mayOrder bool) {
	var refusal *CloudOrderRefusal
	stopped := errors.Is(err, ErrComputeApproval) || errors.Is(err, ErrCloudAcquireUnsent)
	switch {
	case errors.As(err, &refusal):
		if storeErr := x.saveOrderRefusal(ctx, refusal); storeErr != nil {
			x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "acquire-reconcile", "The owner refusal could not be verified. "+storeErr.Error())
			return
		}
		x.recordOutcome(ctx, StatusFailed, OperationFailed, refusedStage, refusal.Error())
	case stopped && mayOrder && x.CloudAcquireReceipt == nil:
		x.recordOutcome(ctx, StatusFailed, OperationFailed, unsentStage, "Server order not sent. "+err.Error())
	case stopped && x.CloudAcquireReceipt == nil, errors.Is(err, ErrCloudAcquireAmbiguous):
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "acquire-reconcile", err.Error())
	case stopped:
		x.recordOutcome(ctx, StatusFailed, OperationFailed, "cloud_admission", err.Error())
	default:
		x.recordOutcome(ctx, StatusFailed, OperationFailed, "acquire-blocked", err.Error())
	}
}

func (x *releaseExecution) bindAcquisition(ctx context.Context, acquired *CloudAcquireResult) bool {
	if err := x.bindOrderReceipt(acquired, time.Now().UTC()); err != nil {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "acquire-reconcile", fmt.Sprintf("Compute Manager receipt could not be safely bound to the durable operation: %v", err))
		return false
	}
	return x.persistTarget(ctx, acquired)
}

func (x *releaseExecution) persistTarget(ctx context.Context, acquired *CloudAcquireResult) bool {
	snapshot, snapshotErr := snapshotForDeployRequest(*x.DeployRequest)
	snapshots, supported := x.repo.(OperationSnapshotRepository)
	if snapshotErr != nil || !supported {
		message := "durable operation snapshot update is unavailable"
		if snapshotErr != nil {
			message = snapshotErr.Error()
		}
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "acquire-reconcile", message)
		return false
	}
	if err := snapshots.UpdateOperationSnapshot(ctx, x.OperationID, snapshot); err != nil {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "acquire-reconcile", fmt.Sprintf("Compute Manager returned instance %s but the exact target could not be persisted: %v", acquired.InstanceID, err))
		return false
	}
	if err := x.running(ctx, "acquire-complete", "Compute Manager quote/admission and exact instance reference are persisted"); err != nil {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "acquire-reconcile", fmt.Sprintf("exact target is persisted but acquisition standing could not be updated: %v", err))
		return false
	}
	return true
}

func (x *releaseExecution) enroll(ctx context.Context) bool {
	if x.cloudComputeEnroller == nil {
		x.recordOutcome(ctx, StatusFailed, OperationFailed, "enrollment-blocked", "Compute Manager enrollment is unavailable; deployment remains blocked")
		return false
	}
	if err := x.running(ctx, "enrolling", "requesting or reconciling persisted Bridge enrollment for the saved target"); err != nil {
		x.logExecutionPersistenceFailure(x.OperationID, x.releaseID, "mark Compute Manager enrollment", err)
		return false
	}
	auth := ComputeAuthorization(x.AuthorizationCheck)
	if err := auth.Check(ctx); err != nil {
		x.enrollmentFailure(ctx, err)
		return false
	}
	enrolled, enrollErr := x.cloudComputeEnroller.EnrollCloudCompute(ctx, CloudEnrollmentRequest{
		AuthorizationCheck: auth, ReceiptExpected: len(x.CloudEnrollmentReceipt) > 0,
		IdempotencyKey:            x.CloudEnrollmentIdempotencyKey,
		AcquisitionIdempotencyKey: x.CloudAcquireIdempotencyKey,
		InstanceID:                x.CloudComputeManagerInstanceID,
	})
	if enrolled != nil && !x.saveEnrollment(ctx, enrolled) {
		return false
	}
	if enrolled == nil && enrollErr == nil {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "enrollment-reconcile", "Compute Manager returned no enrollment receipt or outcome")
		return false
	}
	if enrollErr != nil {
		x.enrollmentFailure(ctx, enrollErr)
		return false
	}
	return x.bridgeReady(ctx, enrolled)
}

func (enrolled *CloudEnrollmentResult) readyFor(instanceID string) bool {
	return enrolled != nil && enrolled.State == "ready" && enrolled.InstanceID == instanceID && strings.TrimSpace(enrolled.BridgeMachineID) != "" && strings.TrimSpace(enrolled.BridgeOperationID) != ""
}

func (x *releaseExecution) saveEnrollment(ctx context.Context, enrolled *CloudEnrollmentResult) bool {
	if len(bytes.TrimSpace(enrolled.Receipt)) == 0 || !json.Valid(enrolled.Receipt) {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "enrollment-reconcile", "Compute Manager returned enrollment standing without a valid persisted receipt")
		return false
	}
	if x.CloudAcquireCompute && enrolled.readyFor(x.CloudComputeManagerInstanceID) {
		// Persist the enrolled machine before S2C creates the deployment.
		// A different machine on replay cannot inherit this review.
		target := "machine:" + enrolled.BridgeMachineID
		if x.CloudTargetID != "" && x.CloudTargetID != target {
			x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "enrollment-reconcile", "Bridge machine changed after the initial enrollment")
			return false
		}
		x.CloudTargetID = target
	}
	x.CloudEnrollmentReceipt = append(json.RawMessage(nil), enrolled.Receipt...)
	snapshot, snapshotErr := snapshotForDeployRequest(*x.DeployRequest)
	snapshots, supported := x.repo.(OperationSnapshotRepository)
	if snapshotErr != nil || !supported {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "enrollment-reconcile", "Compute Manager enrollment receipt was read but fenced snapshot persistence is unavailable")
		return false
	}
	if err := snapshots.UpdateOperationSnapshot(ctx, x.OperationID, snapshot); err != nil {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "enrollment-reconcile", fmt.Sprintf("Compute Manager enrollment receipt was read but could not be saved under the operation fence: %v", err))
		return false
	}
	return true
}

func (x *releaseExecution) enrollmentFailure(ctx context.Context, enrollErr error) {
	if errors.Is(enrollErr, ErrComputeApproval) {
		x.recordOutcome(ctx, StatusFailed, OperationFailed, "cloud_admission", "Server reserved. Enrollment paused. "+enrollErr.Error())
		return
	}
	if errors.Is(enrollErr, ErrCloudEnrollmentPending) || errors.Is(enrollErr, ErrCloudEnrollmentInProgress) || errors.Is(enrollErr, ErrCloudEnrollmentAmbiguous) {
		stage := "enrolling"
		if errors.Is(enrollErr, ErrCloudEnrollmentPending) {
			stage = "awaiting_enrollment"
		}
		if errors.Is(enrollErr, ErrCloudEnrollmentAmbiguous) {
			stage = "enrollment-reconcile"
		}
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, stage, enrollErr.Error())
	} else {
		x.recordOutcome(ctx, StatusFailed, OperationFailed, "enrollment-blocked", enrollErr.Error())
	}
}

func (x *releaseExecution) bridgeReady(ctx context.Context, enrolled *CloudEnrollmentResult) bool {
	if enrolled == nil || len(x.CloudEnrollmentReceipt) == 0 || !enrolled.readyFor(x.CloudComputeManagerInstanceID) {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "enrollment-reconcile", "Compute Manager did not return exact persisted Bridge readiness for the saved target")
		return false
	}
	if err := x.running(ctx, "ready", "Compute Manager persisted Bridge readiness for the exact saved target"); err != nil {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "enrollment-reconcile", fmt.Sprintf("Bridge readiness was read back but operation standing could not be updated: %v", err))
		return false
	}
	return true
}

func (x *releaseExecution) admit(ctx context.Context) bool {
	if len(bytes.TrimSpace(x.CloudManifest)) > 0 {
		guard := StartRequest{CloudManifest: x.CloudManifest,
			CloudSpendQuoteIdempotencyKey: x.CloudSpendQuoteIdempotencyKey,
			CloudComputeManagerInstanceID: x.CloudComputeManagerInstanceID}
		if err := x.validateCloudComputeRequest(ctx, x.ProfileID, guard); err != nil {
			x.recordOutcome(ctx, StatusFailed, OperationFailed, "cloud_admission", err.Error())
			return false
		}
	}
	if err := x.running(ctx, "orchestrate", ""); err != nil {
		x.logExecutionPersistenceFailure(x.OperationID, x.releaseID, "mark operation running", err)
		return false
	}
	return true
}

func (x *releaseExecution) orchestrate(ctx context.Context) bool {
	result, err := x.orch.RunDeploy(ctx, *x.DeployRequest)
	if err != nil {
		operationStatus, releaseStatus, stage := OperationFailed, StatusFailed, "orchestrate"
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			operationStatus, releaseStatus, stage = OperationAmbiguous, StatusAmbiguous, "reconcile"
		}
		x.recordOutcome(ctx, releaseStatus, operationStatus, stage, err.Error())
		return false
	}
	// Completion here covers only the bounded handoff. A later public
	// promotion requires a separate decision and the normal verification path.
	if result != nil && result.Status == StatusTrial {
		x.recordOutcome(ctx, StatusTrial, OperationComplete, "trial", "The website accepted a limited trial. Stable downloads are unchanged.")
		return false
	}
	if result.refusedBeforeDispatch(x.DeployRequest) {
		x.recordOutcome(ctx, StatusFailed, OperationFailed, deploymentUnsent,
			"Deployment stopped before dispatch because approval could not be confirmed. The server is still reserved. Open Server and lease to cancel and retire it.")
		return false
	}
	return x.successful(ctx, result)
}

func (x *releaseExecution) successful(ctx context.Context, result *DeployResult) bool {
	if result != nil && result.Status == "ambiguous" {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "reconcile", "Release status is uncertain. Reconcile this operation before starting another release.")
		return false
	}
	if result == nil || result.Status == "failed" || result.Status == "verify_failed" || result.Status == "blocked" {
		message := x.failureMessage(result)
		x.recordOutcome(ctx, StatusFailed, OperationFailed, "orchestrate", message)
		return false
	}
	return true
}

func (x *releaseExecution) failureMessage(result *DeployResult) string {
	if result == nil || result.Status == "" {
		return "release execution did not reach a successful terminal state"
	}
	if x.HasCloudTarget() {
		for _, step := range result.Steps {
			if step.Status != "failed" {
				continue
			}
			if _, reason, ok := strings.Cut(step.Error, "Scenario to Cloud returned status "); ok && len(reason) < 200 {
				return step.Name + " failed. Scenario to Cloud returned status " + reason
			}
			return step.Name + " failed. Check the saved operation and owner details before retrying."
		}
	}
	return "release execution ended with status " + result.Status
}

func (x *releaseExecution) finish(ctx context.Context) {
	final, getErr := x.repo.Get(ctx, x.releaseID)
	if getErr != nil || final == nil {
		message := "final release state is unavailable after successful orchestration"
		if getErr != nil {
			message = fmt.Sprintf("load final release state: %v", getErr)
		}
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "reconcile", message)
		return
	}
	if final.Status != StatusPublished {
		x.recordOutcome(ctx, StatusAmbiguous, OperationAmbiguous, "reconcile", fmt.Sprintf("orchestration returned success but durable release status is %q", final.Status))
		return
	}
	if x.promoted != nil {
		if err := x.promoted(ctx, x.readinessReviewKey, time.Now().UTC()); err != nil {
			x.recordOutcome(ctx, StatusPublished, OperationFailed, "promote-readiness", err.Error())
			return
		}
	}
	if err := x.updateOperation(ctx, x.OperationID, x.lease, OperationComplete, "complete", ""); err != nil {
		x.logExecutionPersistenceFailure(x.OperationID, x.releaseID, "mark operation complete", err)
		if statusErr := x.repo.UpdateStatus(ctx, x.releaseID, StatusAmbiguous); statusErr != nil && x.log != nil {
			x.log("error", map[string]interface{}{"msg": "could not downgrade release after operation completion persistence failure", "release_id": x.releaseID, "operation_id": x.OperationID, "error": statusErr.Error()})
		}
	}
}

// persistExecutionOutcome records both sides of an asynchronous terminal
// outcome. If either write fails, the side that did persist is downgraded to
// ambiguous so a remote effect cannot appear durably failed or complete while
// its companion operation state is unknown.
func (h *Handler) persistExecutionOutcome(ctx context.Context, operationID, releaseID string, lease *OperationLease, releaseStatus, operationStatus, stage, message string) {
	releaseErr := h.repo.UpdateStatus(ctx, releaseID, releaseStatus)
	operationErr := h.updateOperation(ctx, operationID, lease, operationStatus, stage, message)
	if releaseErr == nil && operationErr == nil {
		return
	}
	if releaseErr == nil {
		if err := h.repo.UpdateStatus(ctx, releaseID, StatusAmbiguous); err != nil {
			releaseErr = fmt.Errorf("mark release ambiguous: %w", err)
		}
	}
	if operationErr == nil {
		if err := h.updateOperation(ctx, operationID, lease, OperationAmbiguous, "reconcile", message); err != nil {
			operationErr = fmt.Errorf("mark operation ambiguous: %w", err)
		}
	}
	if h.log != nil {
		h.log("error", map[string]interface{}{
			"msg":        "persist release execution outcome failed",
			"release_id": releaseID, "operation_id": operationID,
			"release_error": errorString(releaseErr), "operation_error": errorString(operationErr),
		})
	}
}

func (h *Handler) logExecutionPersistenceFailure(operationID, releaseID, action string, err error) {
	if h.log != nil {
		h.log("error", map[string]interface{}{"msg": "release execution persistence failed", "action": action, "release_id": releaseID, "operation_id": operationID, "error": err.Error()})
	}
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (h *Handler) updateOperation(ctx context.Context, operationID string, lease *OperationLease, status, stage, message string) error {
	if fenced, ok := h.repo.(FencedOperationRepository); ok && lease != nil {
		if err := fenced.UpdateOperationFenced(ctx, lease, status, stage, message); err != nil {
			return err
		}
		return fenced.AppendOperationEvent(ctx, lease, status, stage, message)
	}
	return h.repo.UpdateOperation(ctx, operationID, status, stage, message)
}

// ResumeOperations reattaches queued operations after a server restart. A
// running operation may have crossed an external-effect boundary before the
// process stopped, so it is downgraded to ambiguous and left for explicit
// reconciliation instead of being retried automatically.
func (h *Handler) ResumeOperations(ctx context.Context) error {
	if !h.durable {
		return nil
	}
	operations, err := h.repo.ListActiveOperations(ctx)
	if err != nil {
		return err
	}
	var resumeErr error
	for _, operation := range operations {
		if err := h.resumeOperation(ctx, operation); err != nil && resumeErr == nil {
			resumeErr = err
		}

	}
	return resumeErr
}

func (h *Handler) interruptedOperation(ctx context.Context, operation *Operation, message string) error {
	var resumeErr error
	stage, status, releaseStatus := operation.interruptedStanding()
	if stage == refusedStage {
		message = "Compute Manager declined the original order without reserving a server."
	} else if stage == reservationConfirmed {
		message = "The server was reserved before restart. Check the original reservation before continuing."
	}
	if err := h.repo.UpdateOperation(context.WithoutCancel(ctx), operation.ID, status, stage, message); err != nil {
		resumeErr = fmt.Errorf("restore operation %q after restart: %w", operation.ID, err)
	}
	if err := h.repo.UpdateStatus(context.WithoutCancel(ctx), operation.ReleaseID, releaseStatus); err != nil && resumeErr == nil {
		resumeErr = fmt.Errorf("restore release %q after restart: %w", operation.ReleaseID, err)
	}
	return resumeErr
}

func (x *releaseExecution) run(leaseCtx context.Context) {
	if x.CloudAcquireCompute {
		if !x.acquire(leaseCtx) || !x.enroll(leaseCtx) {
			return
		}
	}
	if x.admit(leaseCtx) && x.orchestrate(leaseCtx) {
		x.finish(leaseCtx)
	}
}

func (h *Handler) resumeOperation(ctx context.Context, operation *Operation) error {
	if operation == nil {
		return nil
	}
	if operation.Status == OperationRunning {
		return h.interruptedOperation(ctx, operation, "server restart interrupted an in-flight operation; reconcile the owner effect before retrying")
	}
	if operation.Status != OperationQueued {
		return nil
	}
	request, err := deployRequestFromSnapshot(operation.RequestSnapshot, h.releaseAuthorizationCheck(operation.ReleaseID))
	if err != nil {
		return h.interruptedOperation(ctx, operation, err.Error())
	}
	if request.ReleaseID != operation.ReleaseID || request.ProfileID != operation.ProfileID {
		return h.interruptedOperation(ctx, operation, "durable execution request snapshot does not match operation identity")
	}
	go h.executeRelease(context.WithoutCancel(ctx), operation.ID, request.ReleaseID, request.ReadinessReviewKey, request)
	return nil
}
