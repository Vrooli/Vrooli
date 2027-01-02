package releases

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"deployment-manager/shared"
)

const (
	stagingOrderPrefix = "cloud-provision:" + CloudA2ProfileID
	unsentStage        = "acquire-unsent"
	replacedStage      = "order-replaced"
)

var ErrStagingOrderExists = errors.New("a staging server order is already recorded. Open its activity to check the server or resume the original order")

// Older clients used the profile key alone. Each newly reviewed order can
// now retain its own replay key, even when a prior unsent one is retired.
func (s StartRequest) stagingOrderKey() bool {
	return s.IdempotencyKey == stagingOrderPrefix ||
		(s.ReadinessReviewKey != "" && s.IdempotencyKey == stagingOrderPrefix+":"+s.ReadinessReviewKey)
}

// Run after the transaction has taken the SQLite writer lock and before
// inserting the new operation. Preserve every original request and key.
// A new approval may replace an unsent attempt or follow an order the
// owner has confirmed was refused without allocation or retired.
func admitStagingOrder(ctx context.Context, tx *sql.Tx, operation *Operation) error {
	if !operation.isStagingOrder() {
		return nil
	}
	request, err := deployRequestFromSnapshot(operation.RequestSnapshot, nil)
	if err != nil || !request.CloudAcquireCompute || request.ReadinessReviewKey == "" {
		return ErrStagingOrderExists
	}
	id, err := outstandingStagingOrder(ctx, tx, request.ReadinessReviewKey)
	if err != nil || id == "" {
		return err
	}
	return retireStagingAttempt(ctx, tx, id, operation)
}

// Return the single replaceable order, if any. Terminal owner facts remain
// audit history. Missing or uncertain facts continue to occupy the slot.
func outstandingStagingOrder(ctx context.Context, tx *sql.Tx, reviewKey string) (string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,release_id,status,coalesce(active_stage,''),request_snapshot
 FROM release_operations
 WHERE profile_id=$1 AND (idempotency_key=$2 OR substr(idempotency_key,1,length($2)+1)=$2||':')
`, CloudA2ProfileID, stagingOrderPrefix)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var unsent string
	for rows.Next() {
		var prior Operation
		var raw []byte
		if err := rows.Scan(&prior.ID, &prior.ReleaseID, &prior.Status, &prior.ActiveStage, &raw); err != nil {
			return "", err
		}
		var request durableDeployRequest
		if json.Unmarshal(raw, &request) != nil || request.ReadinessReviewKey == reviewKey {
			return "", ErrStagingOrderExists
		}
		if prior.orderSettled(request) {
			continue
		}
		if !prior.unsentOrder() || unsent != "" {
			return "", ErrStagingOrderExists
		}
		unsent = prior.ID
	}
	return unsent, rows.Err()
}

func (op *Operation) stagingRelease(req durableDeployRequest) bool {
	return req.ProfileID == CloudA2ProfileID && req.CloudAcquireCompute && req.ReleaseID == op.ReleaseID && operationIDForRelease(req.ReleaseID) == op.ID
}

func (op *Operation) orderSettled(req durableDeployRequest) bool {
	if op.Status == OperationCanceled && op.ActiveStage == replacedStage {
		return true
	}
	if !op.stagingRelease(req) {
		return false
	}
	if op.Status == OperationFailed && op.ActiveStage == refusedStage {
		return len(req.CloudOrderRefusal) > 0 && req.validateRefusal(op.ID) == nil
	}
	return req.serverRetired(op)
}

func (op *Operation) settledRetirement(observed bool) bool {
	if observed {
		return op.failedDeployment() || (op.Status == OperationCanceled && op.ActiveStage == reservationRetired)
	}
	return op.Status == OperationComplete || op.Status == OperationCanceled
}

func (req durableDeployRequest) serverRetired(op *Operation) bool {
	if !op.settledRetirement(len(req.CloudRetirementObservation) > 0) {
		return false
	}
	return req.CloudTeardownReceipt != nil && req.CloudTeardownReceipt.State == "released" &&
		req.CloudAcquireReceipt != nil && validateCloudAcquireReceipt(op.ID, req) == nil && validateCloudTeardownReceipt(op.ID, req) == nil
}

func retireStagingAttempt(ctx context.Context, tx *sql.Tx, id string, next *Operation) error {
	now := time.Now().UTC()
	const reason = "Replaced by a newly approved staging order before any server request was sent."
	result, err := tx.ExecContext(ctx, `UPDATE release_operations SET status=$1,active_stage=$2,error=$3,updated_at=$4
 WHERE id=$5 AND NOT EXISTS (SELECT 1 FROM release_operation_leases WHERE operation_id=$5 AND lease_until>CURRENT_TIMESTAMP)
 AND NOT EXISTS (SELECT 1 FROM release_operation_cloud_steps WHERE operation_id=$5)
 AND json_extract(request_snapshot,'$.cloud_acquire_compute')=1
 AND json_extract(request_snapshot,'$.cloud_acquire_receipt') IS NULL
 AND coalesce(json_extract(request_snapshot,'$.cloud_compute_manager_instance_id'),'')=''
 AND json_extract(request_snapshot,'$.cloud_order_refusal') IS NULL`,
		OperationCanceled, replacedStage, reason, now, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return ErrStagingOrderExists
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO release_operation_events (event_id,operation_id,fence,status,active_stage,message,created_at)
 VALUES ($1,$2,coalesce((SELECT fence FROM release_operation_leases WHERE operation_id=$2),0),$3,$4,$5,$6)`,
		"replace:"+next.ID, id, OperationCanceled, replacedStage, reason, now)
	return err
}

func (op *Operation) isStagingOrder() bool {
	return op.ProfileID == CloudA2ProfileID && (op.IdempotencyKey == stagingOrderPrefix || strings.HasPrefix(op.IdempotencyKey, stagingOrderPrefix+":"))
}

func (op *Operation) unsentOrder() bool {
	return op.Status == OperationFailed && op.ActiveStage == unsentStage
}

// Persistence of the receipt precedes publication of the new stage. A crash
// between those writes must not discard a verified refusal or reservation.
func (op *Operation) interruptedStanding() (stage, status, releaseStatus string) {
	var req durableDeployRequest
	if json.Unmarshal(op.RequestSnapshot, &req) != nil || !req.CloudAcquireCompute ||
		req.ReleaseID != op.ReleaseID || req.ProfileID != op.ProfileID {
		return "reconcile", OperationAmbiguous, StatusAmbiguous
	}
	if op.Status != OperationRunning || !op.stagingReservationTarget(req) {
		return "reconcile", OperationAmbiguous, StatusAmbiguous
	}
	return op.interruptedOrder(req)
}

func (op *Operation) interruptedOrder(req durableDeployRequest) (stage, status, releaseStatus string) {
	switch op.ActiveStage {
	case "acquire", "acquire-complete", "enrolling", "ready", reservationConfirmed, "awaiting_enrollment", "enrollment-reconcile", "cloud_admission":
		if op.ActiveStage == "acquire" && len(req.CloudOrderRefusal) > 0 && req.validateRefusal(op.ID) == nil {
			return refusedStage, OperationFailed, StatusFailed
		}
		if req.verifiedReservation(op.ID) {
			return reservationConfirmed, OperationAmbiguous, StatusAmbiguous
		}
		return "acquire-reconcile", OperationAmbiguous, StatusAmbiguous
	case unsentStage, "acquire-blocked", "acquire-reconcile":
		return "acquire-reconcile", OperationAmbiguous, StatusAmbiguous
	}
	// An interrupted deployment or an unknown future stage cannot be
	// downgraded to a purchase lookup by the presence of a receipt.
	return "reconcile", OperationAmbiguous, StatusAmbiguous
}

// Admission of a replacement order and resuming the original must exclude
// each other even when the resume handler read the old status before claim.
func (h *Handler) retryStillCurrent(w http.ResponseWriter, ctx context.Context, previous *Operation) bool {
	op, err := h.repo.GetOperation(ctx, previous.ID)
	if err != nil || op == nil || op.Status != previous.Status || op.ActiveStage != previous.ActiveStage || !op.UpdatedAt.Equal(previous.UpdatedAt) || !bytes.Equal(op.RequestSnapshot, previous.RequestSnapshot) {
		shared.JSONError(w, "This operation changed. Refresh its status before retrying.", http.StatusConflict)
		return false
	}
	return true
}

// A fresh queue entry or an explicit retry of an unsent order is the only
// authority to create. All other recovery paths must obtain an owner receipt.
func (x *releaseExecution) acquisitionAccess(ctx context.Context) (bool, error) {
	op, err := x.repo.GetOperation(ctx, x.OperationID)
	if err != nil || op == nil {
		return false, errors.New("the saved staging order is unavailable")
	}
	switch op.Status {
	case OperationQueued:
		return true, nil
	case OperationRunning:
		return op.ActiveStage == unsentStage, nil
	default:
		return false, errors.New("the saved staging order is no longer active")
	}
}

func (h *Handler) checkedUnsentOrder(w http.ResponseWriter, r *http.Request, op *Operation, req DeployRequest) bool {
	if !op.unsentOrder() {
		return true
	}
	if h.identity == nil || h.readiness == nil || !op.isStagingOrder() || !op.resumesAcquisition(req) {
		shared.JSONError(w, "The original staging approval is unavailable.", http.StatusPreconditionFailed)
		return false
	}
	input := StartRequest{CandidateID: req.CandidateID, DestinationRevisionID: req.DestinationRevisionID,
		AuthorizationEpoch: req.AuthorizationEpoch, Channel: req.Channel, GitCommitHash: req.GitCommitHash,
		ArtifactDigest: req.ArtifactDigest, CloudQualificationReceiptID: req.CloudQualificationReceiptID}
	if err := h.verifyCloudQualification(r.Context(), req.ProfileID, input); err != nil {
		shared.JSONError(w, err.Error(), http.StatusPreconditionFailed)
		return false
	}
	return true
}
