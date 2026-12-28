package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Preserve the failure and every deployment fact. Even an exact receipt
// cannot displace another release, changed deployment, or newer worker.
func (r *SQLRepository) saveRetirementImport(ctx context.Context, op *Operation, d *retirementDecision, saved durableDeployRequest, actor string) error {
	lease, ok := operationLeaseFromContext(ctx)
	if !ok || lease.OperationID != op.ID || !d.importEligible(op, saved) {
		return errors.New("terminal staging order and current lease required")
	}
	if d.step == nil {
		return r.saveStagingResult(ctx, op, saved, stagingResult{
			status: OperationCanceled, stage: reservationRetired, at: saved.CloudTeardownReceipt.PersistedAt,
			message: "Compute Manager confirmed the unused server was already retired. " + actor + " recorded the receipt without requesting retirement.",
		})
	}
	raw, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	if err := validateSnapshotUpdate(op.ID, sql.NullString{String: string(op.RequestSnapshot), Valid: true}, raw); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := d.recordRetirement(ctx, tx, op, lease, raw, saved); err != nil {
		return err
	}
	if err := appendOperationEvent(ctx, tx, &OperationLease{OperationID: op.ID, Owner: lease.Owner, Fence: lease.Fence}, OperationFailed, "retirement-imported", d.message(actor)); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *retirementDecision) importEligible(op *Operation, saved durableDeployRequest) bool {
	if d.review != nil {
		final := *op
		final.Status, final.ActiveStage = OperationFailed, retiredUnapproved
		return d.boundReview(op) && saved.observedRetirement(&final)
	}
	if d.step != nil {
		return d.step.terminalDeployment(op) && saved.observedRetirement(op)
	}
	prior := saved
	prior.CloudTeardownReceipt, prior.CloudRetirementObservation = nil, nil
	if !op.eligibleUnusedOrder(prior) {
		return false
	}
	final := *op
	final.Status, final.ActiveStage = OperationCanceled, reservationRetired
	return saved.observedRetirement(&final)
}

func (step *CloudStep) recordRetirement(ctx context.Context, tx *sql.Tx, op *Operation, lease operationLeaseContext, raw []byte, saved durableDeployRequest) error {
	var closure any
	if step.PublicationClosure != nil {
		b, err := json.Marshal(step.PublicationClosure)
		if err != nil {
			return err
		}
		closure = string(b)
	}
	return closureWrite(tx.ExecContext(ctx, `UPDATE release_operations SET request_snapshot=$1,updated_at=$2
WHERE id=$3 AND release_id=$4 AND profile_id=$5 AND idempotency_key=$6
AND status='failed' AND active_stage=$16 AND request_snapshot=$7
AND EXISTS (SELECT 1 FROM releases WHERE id=$4 AND profile_id=$5 AND idempotency_key=$6 AND channel='staging'
  AND status='failed' AND published_at IS NULL AND readiness_review_key=$8 AND coalesce(deployment_id,'') IN ('',$9))
AND EXISTS (SELECT 1 FROM release_operation_cloud_steps WHERE operation_id=$3
  AND coalesce(deployment_id,'')=$9 AND coalesce(owner_operation_id,'')=$10 AND request_key=$11 AND request_digest=$12
  AND state=$13 AND fence=$14 AND fence<=$15
  AND receipt_json IS $17 AND verification_receipt_json IS $18 AND publication_closure_json IS $19
  AND verification_state IS $20 AND target_verification_state IS $21 AND target_verification_receipt_json IS $22
  AND recovery_state IS $23 AND recovery_idempotency_key IS $24 AND recovery_owner_operation_id IS NULL AND recovery_receipt_json IS NULL
  AND recovery_preview_ref IS NULL AND recovery_release_digest IS NULL AND recovery_target_verification_key IS NULL
  AND recovery_target_verification_request_digest IS NULL AND recovery_target_verification_attempted_at IS NULL
  AND verification_key IS $25 AND verification_request_digest IS $26
  AND target_verification_key IS $27 AND target_verification_request_digest IS $28
  AND verification_attempted_at IS $29 AND target_verification_attempted_at IS $30
  AND recovery_target_verification_receipt_json IS NULL AND recovery_target_verification_state IS NULL)
AND NOT EXISTS (SELECT 1 FROM release_recovery_receipts WHERE release_id=$4)
AND NOT EXISTS (SELECT 1 FROM releases WHERE $9<>'' AND deployment_id=$9 AND id<>$4
  AND status IN ('pending','ambiguous','trial','publishing','published','verify_failed'))
AND NOT EXISTS (SELECT 1 FROM release_operations WHERE id<>$3 AND profile_id=$5
  AND status IN ('queued','running','ambiguous'))`,
		string(raw), saved.CloudTeardownReceipt.PersistedAt, op.ID, op.ReleaseID, op.ProfileID, op.IdempotencyKey, string(op.RequestSnapshot),
		saved.ReadinessReviewKey, step.DeploymentID, step.OwnerOperationID, step.RequestKey, step.RequestDigest, step.State, step.Fence, lease.Fence,
		op.ActiveStage, nullString(string(step.Receipt)), nullString(string(step.VerificationReceipt)), closure, nullString(step.VerificationState),
		nullString(step.TargetVerificationState), nullString(string(step.TargetVerificationReceipt)),
		nullString(step.RecoveryState), nullString(step.RecoveryIdempotencyKey), nullString(step.VerificationKey), nullString(step.VerificationRequestDigest),
		nullString(step.TargetVerificationKey), nullString(step.TargetVerificationRequestDigest),
		nullTime(step.VerificationAttemptedAt), nullTime(step.TargetVerificationAttemptedAt)))
}

func (d *retirementDecision) boundReview(op *Operation) bool {
	return op.Status == OperationAmbiguous && canCloseRelease(d.release.Status) &&
		d.review.ReviewKey == d.release.ReadinessReviewKey && d.step.matchesDispatch(op) &&
		d.step.DeploymentID == d.review.DeploymentID && d.step.noOwnerRecovery()
}

func (d *retirementDecision) message(actor string) string {
	message := "Independent retirement confirmed by Compute Manager and recorded by " + actor + ". No retirement request was sent."
	if d.review == nil {
		return message
	}
	return message + " Closed without promotion. Review " + d.review.ReviewKey + " had approved evidence " + d.review.OriginalEvidenceDigest + " and current evidence " + d.review.CurrentEvidenceDigest + "."
}

// Deciding an unfinished publication first follows the normal release status
// graph. The decision, receipt and lease-fenced event all commit together.
func (d *retirementDecision) recordRetirement(ctx context.Context, tx *sql.Tx, op *Operation, lease operationLeaseContext, raw []byte, saved durableDeployRequest) error {
	final := *op
	if d.review != nil {
		at := saved.CloudTeardownReceipt.PersistedAt
		if err := failCloudRelease(ctx, tx, d.release, at); err != nil {
			return err
		}
		const reason = "Closed without promotion because Compute Manager confirmed retirement. The original journey result is preserved."
		if err := closureWrite(tx.ExecContext(ctx, `UPDATE release_operations SET status='failed',active_stage=$1,completed_at=$2,error=$3
          WHERE id=$4 AND release_id=$5 AND active_stage=$6 AND status='ambiguous' AND request_snapshot=$7`,
			retiredUnapproved, at, reason, op.ID, op.ReleaseID, op.ActiveStage, string(op.RequestSnapshot))); err != nil {
			return err
		}
		final.Status, final.ActiveStage = OperationFailed, retiredUnapproved
	}
	return d.step.recordRetirement(ctx, tx, &final, lease, raw, saved)
}
