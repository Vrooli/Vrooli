package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// A closure is indivisible. Losing the operation fence at any point leaves
// the approval, service and journey checks available for a later decision.
func (r *SQLRepository) closeUnapprovedCloudRelease(ctx context.Context, op *Operation, release *Release, cloud *cloudPublication, c CloudPublicationClosure) error {
	step := cloud.step
	lease, ok := operationLeaseFromContext(ctx)
	if !ok || lease.OperationID != step.OperationID || lease.OperationID != release.OperationID {
		return errors.New("the release lease is required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.recordCloudClosure(ctx, tx, lease, cloud); err != nil {
		return err
	}
	if err := failCloudRelease(ctx, tx, release, c.ClosedAt); err != nil {
		return err
	}
	if err := c.closeOperation(ctx, tx, lease, op, cloud.closureReason()); err != nil {
		return err
	}
	return tx.Commit()
}

func (cloud *cloudPublication) closureReason() string {
	step := cloud.step
	if step.VerificationState == "failed" {
		return "Closed without promotion after a failed health check. The server still serves this build. Review a fix before deploying again."
	}
	switch step.TargetVerificationState {
	case "failed":
		return "Closed without promotion after a failed customer journey. The server still serves this build. Review a fix before deploying again."
	case JourneyNotStarted:
		return "Closed without promotion. The customer journey never started. The server was serving this build at closure."
	case JourneyInconclusive:
		return "Closed without promotion. The journey ended without a usable observation. The server was serving this build at closure."
	default:
		if cloud.Publication == nil {
			return "Closed without promotion after the review changed. The server was serving this build at closure."
		}
		return closureReason
	}
}

func closureWrite(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("cloud publication or lease changed")
	}
	return nil
}

func (c CloudPublicationClosure) recordCloudClosure(ctx context.Context, tx *sql.Tx, lease operationLeaseContext, cloud *cloudPublication) error {
	step := cloud.step
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	state, reason := "closed_unverified", step.Reason
	key := step.RecoveryIdempotencyKey
	var recovery, next string
	if cloud.Publication == nil && (step.State == "recovery_decision_required" || step.TargetVerificationState == "passed") {
		state, reason = "closed_direct", cloud.closureReason()
	} else if step.TargetVerificationState == "passed" {
		state, reason = "recovery_decision_required", "The original service and customer journey checks passed."
		key, recovery = CloudRecoveryIdempotencyKey(lease.OperationID), "awaiting_human_recovery"
		next = "An independent human decision is required to start recovery."
	}
	// Preserve an earlier authorized closure if a legacy recovery lookup
	// subsequently marked that exact direct activation unresolved.
	var prior any
	if step.PublicationClosure != nil {
		encoded, err := json.Marshal(step.PublicationClosure)
		if err != nil {
			return err
		}
		prior = string(encoded)
	}
	return closureWrite(tx.ExecContext(ctx, `UPDATE release_operation_cloud_steps
        SET publication_closure_json=COALESCE(publication_closure_json,$1), state=$2, reason=$3,
            recovery_idempotency_key=$4, recovery_state=$5,
            recovery_reason=$6, updated_at=$7, fence=$8
        WHERE operation_id=$9 AND deployment_id=$10 AND fence<=$8 AND state=$11
          AND verification_state=$18 AND target_verification_state IS $12
          AND target_verification_key IS $13 AND target_verification_request_digest IS $14
          AND publication_closure_json IS $19 AND recovery_state IS $20
          AND (recovery_idempotency_key IS NULL OR recovery_idempotency_key=$4)
          AND receipt_json=$15 AND verification_receipt_json=$16 AND target_verification_receipt_json IS $17
          AND owner_operation_id IS $21 AND request_digest=$22 AND verification_request_digest=$23
          AND recovery_owner_operation_id IS NULL AND recovery_preview_ref IS NULL AND recovery_receipt_json IS NULL
          AND recovery_release_digest IS NULL AND recovery_target_verification_state IS NULL
          AND recovery_target_verification_key IS NULL AND recovery_target_verification_request_digest IS NULL
          AND recovery_target_verification_attempted_at IS NULL AND recovery_target_verification_receipt_json IS NULL`,
		string(raw), state, reason, nullString(key), nullString(recovery), nullString(next), c.ClosedAt, lease.Fence,
		lease.OperationID, c.DeploymentID, step.State, nullString(step.TargetVerificationState), nullString(step.TargetVerificationKey),
		nullString(step.TargetVerificationRequestDigest), string(step.Receipt), string(step.VerificationReceipt), nullString(string(step.TargetVerificationReceipt)),
		step.VerificationState, prior, nullString(step.RecoveryState), nullString(step.OwnerOperationID), step.RequestDigest, step.VerificationRequestDigest))
}

func failCloudRelease(ctx context.Context, tx *sql.Tx, release *Release, at time.Time) error {
	// Follow the normal reconciliation transition inside this transaction.
	from := release.Status
	if from == StatusFailed {
		return closureWrite(tx.ExecContext(ctx, `UPDATE releases SET updated_at=$1
            WHERE id=$2 AND status='failed' AND readiness_review_key=$3 AND deployment_id=$4 AND published_at IS NULL`,
			at, release.ID, release.ReadinessReviewKey, release.DeploymentID))
	}
	for _, to := range []string{StatusPending, StatusFailed} {
		if err := ReleaseStatus(from).ValidateTransition(ReleaseStatus(to)); err != nil {
			return err
		}
		if err := closureWrite(tx.ExecContext(ctx, `UPDATE releases SET status=$1,updated_at=$2
            WHERE id=$3 AND status=$4 AND readiness_review_key=$5 AND deployment_id=$6 AND published_at IS NULL`,
			to, at, release.ID, from, release.ReadinessReviewKey, release.DeploymentID)); err != nil {
			return err
		}
		from = to
	}
	return nil
}

func (c CloudPublicationClosure) closeOperation(ctx context.Context, tx *sql.Tx, lease operationLeaseContext, op *Operation, reason string) error {
	if err := closureWrite(tx.ExecContext(ctx, `UPDATE release_operations SET status='failed', active_stage='closed-unapproved',
        completed_at=$1,updated_at=$1,error=$2 WHERE id=$3 AND release_id=$4 AND status=$5 AND request_snapshot=$6
        AND NOT EXISTS (SELECT 1 FROM release_recovery_receipts WHERE release_id=$4)`,
		c.ClosedAt, reason, lease.OperationID, op.ReleaseID, op.Status, string(op.RequestSnapshot))); err != nil {
		return err
	}
	return closureWrite(tx.ExecContext(ctx, `INSERT INTO release_operation_events
        (event_id,operation_id,fence,status,active_stage,message,created_at)
        SELECT $1,operation_id,fence,'failed','closed-unapproved',$2,$3 FROM release_operation_leases
        WHERE operation_id=$4 AND owner=$5 AND fence=$6 AND lease_until>CURRENT_TIMESTAMP`,
		"close-unapproved:"+lease.OperationID+":"+lease.Owner, reason, c.ClosedAt, lease.OperationID, lease.Owner, lease.Fence))
}
