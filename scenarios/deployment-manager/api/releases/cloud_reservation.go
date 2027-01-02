package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"deployment-manager/shared"
)

const reservationCanceled = "reservation-canceled"

type reservationRepository interface {
	saveStagingResult(context.Context, *Operation, durableDeployRequest, stagingResult) error
}

// An interrupted deployment can also have an acquisition receipt. Only
// stages reached before deployment are candidates, never general recovery.
func (op *Operation) stoppedBeforeDeployment() bool {
	switch op.Status {
	case OperationFailed:
		return op.ActiveStage == "cloud_admission" || op.ActiveStage == "enrollment-blocked" || op.ActiveStage == deploymentUnsent
	case OperationAmbiguous:
		switch op.ActiveStage {
		case reservationConfirmed, "awaiting_enrollment", "enrolling", "enrollment-reconcile":
			return true
		}
	}
	return false
}

func (op *Operation) stagingReservationTarget(req durableDeployRequest) bool {
	return op.isStagingOrder() &&
		req.CloudAcquireCompute && req.Channel == "staging" && req.CloudExistingDeploymentID == "" &&
		req.CloudAcquireIdempotencyKey == "dm-acquire:"+op.ID &&
		req.IdempotencyKey == op.IdempotencyKey && req.ReadinessReviewKey != ""
}

func (h *Handler) cancelReservation(w http.ResponseWriter, ctx context.Context, op *Operation, req *durableDeployRequest) bool {
	store, ok := h.repo.(reservationRepository)
	if !ok || !op.stoppedBeforeDeployment() {
		shared.JSONError(w, "Only a stopped, unused staging reservation can be canceled here. Check the server order and any deployment first.", http.StatusConflict)
		return false
	}
	actor, ok := h.retirementActor(w, ctx)
	if !ok {
		return false
	}
	order, ok := h.stagingOrderRequest(w, ctx, op, req)
	if !ok {
		return false
	}
	receipt, err := pendingCloudTeardown(op.ID, *req, time.Now().UTC())
	if err != nil {
		shared.JSONError(w, "The saved server receipt does not match this reservation. Check the original order in Compute Manager.", http.StatusConflict)
		return false
	}
	// A previous check cannot authorize cancellation. Reconfirm the saved
	// server under this lease before committing any decision or release intent.
	if h.cloudComputeAcquirer == nil {
		shared.JSONError(w, "Compute Manager is unavailable. The reservation is unchanged. Try again later.", http.StatusServiceUnavailable)
		return false
	}
	if _, err := h.observeOrder(ctx, order, req); err != nil {
		shared.JSONError(w, err.Error(), http.StatusConflict)
		return false
	}
	receipt.PersistedAt = time.Now().UTC()
	req.CloudTeardownReceipt = receipt
	result := stagingResult{status: OperationCanceled, stage: reservationCanceled, at: receipt.PersistedAt,
		message: "Staging reservation canceled before deployment by " + actor + ". Server retirement requested."}
	if err := store.saveStagingResult(ctx, op, *req, result); err != nil {
		shared.JSONError(w, "Couldn’t verify an unused reservation. Check the saved order and any deployment before trying again.", http.StatusConflict)
		return false
	}
	return true
}

func (h *Handler) retirementActor(w http.ResponseWriter, ctx context.Context) (string, bool) {
	if h.actor == nil {
		return "authorized operator", true
	}
	actor, err := h.actor(ctx)
	if err != nil || strings.TrimSpace(actor) == "" {
		shared.JSONError(w, "A verified operator is required for this retirement decision.", http.StatusForbidden)
		return "", false
	}
	return actor, true
}

type stagingResult struct {
	status, stage, message string
	at                     time.Time
}

func (result stagingResult) eventID(lease operationLeaseContext) string {
	if result.stage == reservationRetired {
		return "import:" + lease.OperationID
	}
	if result.status == OperationCanceled {
		return "cancel:" + lease.OperationID
	}
	// A later enrollment can lose contact again. Each successful check
	// owns its own event, even on the same purchase.
	return fmt.Sprintf("check:%s:%d", lease.OperationID, lease.Fence)
}

func (result stagingResult) failureReason() string {
	if result.status == OperationFailed {
		return result.message
	}
	return ""
}

// Acquisition evidence and cancellation both require an unchanged, undeployed
// release. The snapshot, operation, release and fenced event commit together.
func (repo *SQLRepository) saveStagingResult(ctx context.Context, op *Operation, req durableDeployRequest, result stagingResult) error {
	lease, ok := operationLeaseFromContext(ctx)
	if !ok || lease.OperationID != op.ID {
		return errors.New("the release lease is required")
	}
	snapshot, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if err := validateSnapshotUpdate(op.ID, sql.NullString{String: string(op.RequestSnapshot), Valid: true}, snapshot); err != nil {
		return err
	}
	tx, err := repo.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := op.writeStagingResult(ctx, tx, req, snapshot, result); err != nil {
		return err
	}
	if err := closureWrite(tx.ExecContext(ctx, `INSERT INTO release_operation_events
	(event_id,operation_id,fence,status,active_stage,message,created_at)
	SELECT $1,operation_id,fence,$2,$3,$4,$5 FROM release_operation_leases
	WHERE operation_id=$6 AND owner=$7 AND fence=$8 AND lease_until>CURRENT_TIMESTAMP`,
		result.eventID(lease), result.status, result.stage, result.message, result.at, op.ID, lease.Owner, lease.Fence)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	op.Status, op.ActiveStage, op.Error = result.status, result.stage, result.failureReason()
	op.RequestSnapshot, op.UpdatedAt, op.CompletedAt = snapshot, result.at, &result.at
	return nil
}

func (op *Operation) writeStagingResult(ctx context.Context, tx *sql.Tx, req durableDeployRequest, snapshot []byte, result stagingResult) error {
	if err := op.verifyDispatchHistory(ctx, tx); err != nil {
		return err
	}
	if err := closureWrite(tx.ExecContext(ctx, `UPDATE release_operations
	SET status=$1,active_stage=$2,error=$13,request_snapshot=$3,completed_at=$4,updated_at=$4
	WHERE id=$5 AND release_id=$6 AND profile_id=$7 AND status=$8 AND active_stage=$9 AND request_snapshot=$10
	AND NOT EXISTS (SELECT 1 FROM release_operation_cloud_steps WHERE operation_id=$5)
	AND EXISTS (SELECT 1 FROM releases WHERE id=$6 AND profile_id=$7 AND status=$8 AND channel='staging'
		AND idempotency_key=$11 AND readiness_review_key=$12 AND coalesce(deployment_id,'')='' AND published_at IS NULL)`,
		result.status, result.stage, string(snapshot), result.at, op.ID, op.ReleaseID, op.ProfileID, op.Status, op.ActiveStage, string(op.RequestSnapshot), op.IdempotencyKey, req.ReadinessReviewKey, nullString(result.failureReason()))); err != nil {
		return err
	}
	if result.status == OperationAmbiguous {
		return op.resolveStagingRelease(ctx, tx, StatusAmbiguous, result.at)
	}
	return op.resolveStagingRelease(ctx, tx, StatusFailed, result.at)
}

// Apply the normal release status graph in the same transaction as the
// receipt and operation standing. An uncertain attempt settles via pending.
func (op *Operation) resolveStagingRelease(ctx context.Context, tx *sql.Tx, status string, at time.Time) error {
	from := op.Status
	if from == status {
		return nil
	}
	for _, to := range []string{StatusPending, status} {
		if err := ReleaseStatus(from).ValidateTransition(ReleaseStatus(to)); err != nil {
			return err
		}
		if err := closureWrite(tx.ExecContext(ctx, `UPDATE releases SET status=$1,updated_at=$2 WHERE id=$3 AND status=$4`, to, at, op.ReleaseID, from)); err != nil {
			return err
		}
		from = to
	}
	return nil
}
