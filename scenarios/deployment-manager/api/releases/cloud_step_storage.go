package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"deployment-manager/shared"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func sameCloudLeaseRenewalReceipt(a, b *CloudLeaseRenewalReceipt) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return sameLeaseRenewalIntent(a, b) && a.NewExpiresAt.Equal(b.NewExpiresAt) && a.State == b.State && a.Reason == b.Reason && a.PersistedAt.Equal(b.PersistedAt) && sameRenewalOwnerReceipt(a.OwnerReceipt, b.OwnerReceipt)
}

func sameRenewalOwnerReceipt(a, b json.RawMessage) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == 0 && len(b) == 0
	}
	left, right := &instancev1.RenewalReceipt{}, &instancev1.RenewalReceipt{}
	return protojson.Unmarshal(a, left) == nil && protojson.Unmarshal(b, right) == nil && proto.Equal(left, right)
}

func validCloudLeaseRenewalAdvance(a, b *CloudLeaseRenewalReceipt) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if !sameLeaseRenewalIntent(a, b) {
		return false
	}
	if sameCloudLeaseRenewalReceipt(a, b) {
		return true
	}
	return renewalCanAdvance(a, b)
}

func sameCloudTeardownReceipt(a, b *CloudTeardownReceipt) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return sameTeardownIntent(a, b) && a.State == b.State && a.Reason == b.Reason && a.PersistedAt.Equal(b.PersistedAt) && string(a.OwnerReceipt) == string(b.OwnerReceipt)
}

func validCloudTeardownAdvance(a, b *CloudTeardownReceipt) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if !sameTeardownIntent(a, b) {
		return false
	}
	if sameCloudTeardownReceipt(a, b) {
		return true
	}
	return teardownCanAdvance(a, b)
}

func sameCloudAcquireReceipt(a, b *CloudAcquireReceipt) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	// SourceReceipt is protojson from a generated CM message. Whitespace and
	// equivalent JSON field spelling are not source changes; the deterministic
	// protobuf fingerprint binds the typed CM response while the stored JSON is
	// independently decoded and fingerprint-validated on every read/write.
	return sameAcquireIntent(a, b) && a.InstanceID == b.InstanceID && a.TargetManifestSHA256 == b.TargetManifestSHA256 && a.SourceFingerprint == b.SourceFingerprint && a.PersistedAt.Equal(b.PersistedAt)
}

func (r *SQLRepository) RecordCloudStep(ctx context.Context, step CloudStep) error {
	return recordCloudStep(ctx, r.db, step)
}

func recordCloudStep(ctx context.Context, db shared.DBTX, step CloudStep) error {
	if step.OperationID == "" || step.RequestKey == "" || step.RequestDigest == "" || step.State == "" {
		return fmt.Errorf("cloud step operation, request key, digest and state are required")
	}
	step.UpdatedAt = time.Now().UTC()
	if lease, ok := operationLeaseFromContext(ctx); ok {
		if lease.OperationID != step.OperationID {
			return fmt.Errorf("cloud step lease does not authorize this operation")
		}
		step.Fence = lease.Fence
	}
	result, err := db.ExecContext(ctx, `
		INSERT INTO release_operation_cloud_steps
			(operation_id, fence, request_key, request_digest, state, deployment_id, owner_operation_id, receipt_json, verification_receipt_json, verification_key, verification_request_digest, verification_state, verification_attempted_at, recovery_idempotency_key, recovery_owner_operation_id, recovery_state, recovery_preview_ref, recovery_receipt_json, recovery_reason, managed_dns_state, managed_dns_reason, managed_dns_evidence_sha256, target_verification_receipt_json, target_verification_key, target_verification_request_digest, target_verification_state, target_verification_attempted_at, recovery_release_digest, recovery_target_verification_receipt_json, recovery_target_verification_key, recovery_target_verification_request_digest, recovery_target_verification_state, recovery_target_verification_attempted_at, reason, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35)
		ON CONFLICT (operation_id) DO UPDATE SET
			fence = EXCLUDED.fence,
			state = EXCLUDED.state,
			deployment_id = COALESCE(EXCLUDED.deployment_id, release_operation_cloud_steps.deployment_id),
			owner_operation_id = COALESCE(EXCLUDED.owner_operation_id, release_operation_cloud_steps.owner_operation_id),
			receipt_json = COALESCE(EXCLUDED.receipt_json, release_operation_cloud_steps.receipt_json),
			verification_receipt_json = COALESCE(EXCLUDED.verification_receipt_json, release_operation_cloud_steps.verification_receipt_json),
			verification_key = COALESCE(EXCLUDED.verification_key, release_operation_cloud_steps.verification_key),
			verification_request_digest = COALESCE(EXCLUDED.verification_request_digest, release_operation_cloud_steps.verification_request_digest),
			verification_state = COALESCE(EXCLUDED.verification_state, release_operation_cloud_steps.verification_state),
			verification_attempted_at = COALESCE(EXCLUDED.verification_attempted_at, release_operation_cloud_steps.verification_attempted_at),
			recovery_idempotency_key = COALESCE(EXCLUDED.recovery_idempotency_key, release_operation_cloud_steps.recovery_idempotency_key),
			recovery_owner_operation_id = COALESCE(EXCLUDED.recovery_owner_operation_id, release_operation_cloud_steps.recovery_owner_operation_id),
			recovery_state = COALESCE(EXCLUDED.recovery_state, release_operation_cloud_steps.recovery_state),
			recovery_preview_ref = COALESCE(EXCLUDED.recovery_preview_ref, release_operation_cloud_steps.recovery_preview_ref),
			recovery_receipt_json = COALESCE(EXCLUDED.recovery_receipt_json, release_operation_cloud_steps.recovery_receipt_json),
			recovery_reason = COALESCE(EXCLUDED.recovery_reason, release_operation_cloud_steps.recovery_reason),
			managed_dns_state = COALESCE(EXCLUDED.managed_dns_state, release_operation_cloud_steps.managed_dns_state),
			managed_dns_reason = COALESCE(EXCLUDED.managed_dns_reason, release_operation_cloud_steps.managed_dns_reason),
			managed_dns_evidence_sha256 = COALESCE(EXCLUDED.managed_dns_evidence_sha256, release_operation_cloud_steps.managed_dns_evidence_sha256),
			target_verification_receipt_json = COALESCE(EXCLUDED.target_verification_receipt_json, release_operation_cloud_steps.target_verification_receipt_json),
			target_verification_key = COALESCE(EXCLUDED.target_verification_key, release_operation_cloud_steps.target_verification_key),
			target_verification_request_digest = COALESCE(EXCLUDED.target_verification_request_digest, release_operation_cloud_steps.target_verification_request_digest),
			target_verification_state = COALESCE(EXCLUDED.target_verification_state, release_operation_cloud_steps.target_verification_state),
			target_verification_attempted_at = COALESCE(EXCLUDED.target_verification_attempted_at, release_operation_cloud_steps.target_verification_attempted_at),
			recovery_release_digest = COALESCE(EXCLUDED.recovery_release_digest, release_operation_cloud_steps.recovery_release_digest),
			recovery_target_verification_receipt_json = COALESCE(EXCLUDED.recovery_target_verification_receipt_json, release_operation_cloud_steps.recovery_target_verification_receipt_json),
			recovery_target_verification_key = COALESCE(EXCLUDED.recovery_target_verification_key, release_operation_cloud_steps.recovery_target_verification_key),
			recovery_target_verification_request_digest = COALESCE(EXCLUDED.recovery_target_verification_request_digest, release_operation_cloud_steps.recovery_target_verification_request_digest),
			recovery_target_verification_state = COALESCE(EXCLUDED.recovery_target_verification_state, release_operation_cloud_steps.recovery_target_verification_state),
			recovery_target_verification_attempted_at = COALESCE(EXCLUDED.recovery_target_verification_attempted_at, release_operation_cloud_steps.recovery_target_verification_attempted_at),
			reason = EXCLUDED.reason,
			updated_at = EXCLUDED.updated_at
		WHERE release_operation_cloud_steps.request_key = EXCLUDED.request_key
		  AND release_operation_cloud_steps.request_digest = EXCLUDED.request_digest
		  AND (release_operation_cloud_steps.recovery_idempotency_key IS NULL OR release_operation_cloud_steps.recovery_idempotency_key = EXCLUDED.recovery_idempotency_key)
		  AND (release_operation_cloud_steps.recovery_owner_operation_id IS NULL OR release_operation_cloud_steps.recovery_owner_operation_id = EXCLUDED.recovery_owner_operation_id)
		  AND (release_operation_cloud_steps.recovery_preview_ref IS NULL OR release_operation_cloud_steps.recovery_preview_ref = EXCLUDED.recovery_preview_ref)
		  AND (release_operation_cloud_steps.recovery_receipt_json IS NULL OR release_operation_cloud_steps.recovery_receipt_json = EXCLUDED.recovery_receipt_json)
		  AND (release_operation_cloud_steps.recovery_release_digest IS NULL OR release_operation_cloud_steps.recovery_release_digest = EXCLUDED.recovery_release_digest)
		  AND (release_operation_cloud_steps.recovery_target_verification_key IS NULL OR release_operation_cloud_steps.recovery_target_verification_key = EXCLUDED.recovery_target_verification_key)
		  AND (release_operation_cloud_steps.recovery_target_verification_request_digest IS NULL OR release_operation_cloud_steps.recovery_target_verification_request_digest = EXCLUDED.recovery_target_verification_request_digest)
		  AND (release_operation_cloud_steps.verification_key IS NULL OR release_operation_cloud_steps.verification_key = EXCLUDED.verification_key)
		  AND (release_operation_cloud_steps.verification_request_digest IS NULL OR release_operation_cloud_steps.verification_request_digest = EXCLUDED.verification_request_digest)
		  AND (release_operation_cloud_steps.target_verification_key IS NULL OR release_operation_cloud_steps.target_verification_key = EXCLUDED.target_verification_key)
		  AND (release_operation_cloud_steps.target_verification_request_digest IS NULL OR release_operation_cloud_steps.target_verification_request_digest = EXCLUDED.target_verification_request_digest)
		  AND release_operation_cloud_steps.fence <= EXCLUDED.fence
	`, step.OperationID, step.Fence, step.RequestKey, step.RequestDigest, step.State,
		nullString(step.DeploymentID), nullString(step.OwnerOperationID), nullString(string(step.Receipt)), nullString(string(step.VerificationReceipt)),
		nullString(step.VerificationKey), nullString(step.VerificationRequestDigest), nullString(step.VerificationState), nullTime(step.VerificationAttemptedAt),
		nullString(step.RecoveryIdempotencyKey), nullString(step.RecoveryOwnerOperationID), nullString(step.RecoveryState), nullString(step.RecoveryPreviewRef), nullString(string(step.RecoveryReceipt)), nullString(step.RecoveryReason), nullString(step.ManagedDNSState), nullString(step.ManagedDNSReason), nullString(step.ManagedDNSEvidenceSHA256), nullString(string(step.TargetVerificationReceipt)), nullString(step.TargetVerificationKey), nullString(step.TargetVerificationRequestDigest), nullString(step.TargetVerificationState), nullTime(step.TargetVerificationAttemptedAt), nullString(step.RecoveryReleaseDigest), nullString(string(step.RecoveryTargetVerificationReceipt)), nullString(step.RecoveryTargetVerificationKey), nullString(step.RecoveryTargetVerificationRequestDigest), nullString(step.RecoveryTargetVerificationState), nullTime(step.RecoveryTargetVerificationAttemptedAt), nullString(step.Reason), step.UpdatedAt)
	if err != nil {
		return fmt.Errorf("record cloud step: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("cloud step identity conflicts with the durable request")
	}
	return nil
}

func (r *SQLRepository) GetCloudStep(ctx context.Context, operationID string) (*CloudStep, error) {
	step := &CloudStep{}
	var closure sql.NullString
	var deploymentID, ownerOperationID, receipt, verificationReceipt, verificationKey, verificationDigest, verificationState, recoveryKey, recoveryOperationID, recoveryState, recoveryPreview, recoveryReceipt, recoveryReleaseDigest, recoveryReason, managedDNSState, managedDNSReason, managedDNSEvidenceSHA256, targetVerificationReceipt, targetVerificationKey, targetVerificationDigest, targetVerificationState, recoveryTargetVerificationReceipt, recoveryTargetVerificationKey, recoveryTargetVerificationDigest, recoveryTargetVerificationState, reason sql.NullString
	var verificationAttemptedAt, targetVerificationAttemptedAt, recoveryTargetVerificationAttemptedAt sql.NullTime
	err := r.db.QueryRowContext(ctx, `
		SELECT operation_id, fence, request_key, request_digest, state, deployment_id, owner_operation_id, receipt_json, verification_receipt_json, verification_key, verification_request_digest, verification_state, verification_attempted_at, recovery_idempotency_key, recovery_owner_operation_id, recovery_state, recovery_preview_ref, recovery_receipt_json, recovery_reason, managed_dns_state, managed_dns_reason, managed_dns_evidence_sha256, target_verification_receipt_json, target_verification_key, target_verification_request_digest, target_verification_state, target_verification_attempted_at, recovery_release_digest, recovery_target_verification_receipt_json, recovery_target_verification_key, recovery_target_verification_request_digest, recovery_target_verification_state, recovery_target_verification_attempted_at, reason, updated_at, publication_closure_json
		FROM release_operation_cloud_steps WHERE operation_id = $1
	`, operationID).Scan(&step.OperationID, &step.Fence, &step.RequestKey, &step.RequestDigest, &step.State, &deploymentID, &ownerOperationID, &receipt, &verificationReceipt, &verificationKey, &verificationDigest, &verificationState, &verificationAttemptedAt, &recoveryKey, &recoveryOperationID, &recoveryState, &recoveryPreview, &recoveryReceipt, &recoveryReason, &managedDNSState, &managedDNSReason, &managedDNSEvidenceSHA256, &targetVerificationReceipt, &targetVerificationKey, &targetVerificationDigest, &targetVerificationState, &targetVerificationAttemptedAt, &recoveryReleaseDigest, &recoveryTargetVerificationReceipt, &recoveryTargetVerificationKey, &recoveryTargetVerificationDigest, &recoveryTargetVerificationState, &recoveryTargetVerificationAttemptedAt, &reason, &step.UpdatedAt, &closure)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	step.DeploymentID, step.OwnerOperationID, step.Reason = deploymentID.String, ownerOperationID.String, reason.String
	step.ManagedDNSState, step.ManagedDNSReason, step.ManagedDNSEvidenceSHA256 = managedDNSState.String, managedDNSReason.String, managedDNSEvidenceSHA256.String
	step.RecoveryIdempotencyKey, step.RecoveryOwnerOperationID = recoveryKey.String, recoveryOperationID.String
	step.RecoveryState, step.RecoveryPreviewRef, step.RecoveryReason = recoveryState.String, recoveryPreview.String, recoveryReason.String
	step.VerificationKey, step.VerificationRequestDigest, step.VerificationState = verificationKey.String, verificationDigest.String, verificationState.String
	step.TargetVerificationKey, step.TargetVerificationRequestDigest, step.TargetVerificationState = targetVerificationKey.String, targetVerificationDigest.String, targetVerificationState.String
	step.RecoveryTargetVerificationKey, step.RecoveryTargetVerificationRequestDigest, step.RecoveryTargetVerificationState = recoveryTargetVerificationKey.String, recoveryTargetVerificationDigest.String, recoveryTargetVerificationState.String
	if verificationAttemptedAt.Valid {
		value := verificationAttemptedAt.Time
		step.VerificationAttemptedAt = &value
	}
	if targetVerificationAttemptedAt.Valid {
		value := targetVerificationAttemptedAt.Time
		step.TargetVerificationAttemptedAt = &value
	}
	if recoveryTargetVerificationAttemptedAt.Valid {
		value := recoveryTargetVerificationAttemptedAt.Time
		step.RecoveryTargetVerificationAttemptedAt = &value
	}
	if closure.Valid {
		if err := json.Unmarshal([]byte(closure.String), &step.PublicationClosure); err != nil {
			return nil, fmt.Errorf("decode cloud publication closure: %w", err)
		}
	}
	step.Receipt = optionalReceipt(receipt)
	step.VerificationReceipt = optionalReceipt(verificationReceipt)
	step.TargetVerificationReceipt = optionalReceipt(targetVerificationReceipt)
	step.RecoveryTargetVerificationReceipt = optionalReceipt(recoveryTargetVerificationReceipt)
	step.RecoveryReceipt = optionalReceipt(recoveryReceipt)
	step.RecoveryReleaseDigest = recoveryReleaseDigest.String
	return step, nil
}

func sameLeaseRenewalInstance(a, b *CloudLeaseRenewalReceipt) bool {
	return a.SchemaVersion == b.SchemaVersion && a.OperationID == b.OperationID && a.ReleaseID == b.ReleaseID && a.ProfileID == b.ProfileID && a.RenewalKey == b.RenewalKey && a.AcquisitionReceiptFingerprint == b.AcquisitionReceiptFingerprint && a.InstanceID == b.InstanceID && a.Provider == b.Provider && a.ProviderInstanceID == b.ProviderInstanceID
}

func sameLeaseRenewalIntent(a, b *CloudLeaseRenewalReceipt) bool {
	return sameLeaseRenewalInstance(a, b) && a.OldExpiresAt.Equal(b.OldExpiresAt) && a.RequestedUntil.Equal(b.RequestedUntil) && a.QuoteKey == b.QuoteKey && a.QuoteFingerprint == b.QuoteFingerprint && a.AuthorizationFact == b.AuthorizationFact
}

func sameTeardownInstance(a, b *CloudTeardownReceipt) bool {
	return a.SchemaVersion == b.SchemaVersion && a.OperationID == b.OperationID && a.ReleaseID == b.ReleaseID && a.ProfileID == b.ProfileID && a.TeardownKey == b.TeardownKey && a.AcquisitionReceiptFingerprint == b.AcquisitionReceiptFingerprint && a.InstanceID == b.InstanceID && a.Provider == b.Provider && a.ProviderInstanceID == b.ProviderInstanceID
}

func sameTeardownIntent(a, b *CloudTeardownReceipt) bool {
	return sameTeardownInstance(a, b) && a.TargetManifestSHA256 == b.TargetManifestSHA256
}

func sameAcquireIntent(a, b *CloudAcquireReceipt) bool {
	return a.SchemaVersion == b.SchemaVersion && a.OperationID == b.OperationID && a.ReleaseID == b.ReleaseID && a.ProfileID == b.ProfileID && a.AcquireKey == b.AcquireKey
}

func renewalCanAdvance(a, b *CloudLeaseRenewalReceipt) bool {
	if slices.Contains([]string{"pending", "blocked", "due"}, a.State) && slices.Contains([]string{"pending", "blocked", "renewed"}, b.State) && (b.OwnerReceipt != nil || b.State == "blocked") {
		return true
	}
	if a.State == "pending" && b.State == "pending" && a.OwnerReceipt == nil && b.OwnerReceipt == nil {
		return true
	}
	return false
}

func teardownCanAdvance(a, b *CloudTeardownReceipt) bool {
	if !a.PersistedAt.Equal(b.PersistedAt) || (a.State != "pending" && a.State != "ambiguous") {
		return false
	}
	// Only a lost initial reply can change standing without owner proof.
	// validateCloudTeardownReceipt binds every new proof to the same target.
	return len(b.OwnerReceipt) > 0 ||
		(a.State == "pending" && len(a.OwnerReceipt) == 0 && b.State == "ambiguous")
}

func optionalReceipt(value sql.NullString) json.RawMessage {
	if !value.Valid {
		return nil
	}
	return json.RawMessage(value.String)
}
