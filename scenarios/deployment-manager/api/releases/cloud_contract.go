package releases

import (
	"context"
	"encoding/json"
	"time"
)

// CloudRecoveryHandoff projects only durable DM-owned facts for phone review.
// It is bound to the canonical release operation and does not authorize S2C.
type CloudRecoveryHandoff struct {
	OperationID           string    `json:"operation_id"`
	ReleaseID             string    `json:"release_id"`
	DeploymentID          string    `json:"deployment_id"`
	RecoveryKey           string    `json:"recovery_idempotency_key"`
	State                 string    `json:"state"`
	FailureKind           string    `json:"failure_kind,omitempty"`
	CandidateID           string    `json:"candidate_id,omitempty"`
	EvidenceRunID         string    `json:"evidence_run_id,omitempty"`
	CurrentReleaseDigest  string    `json:"current_release_digest,omitempty"`
	CurrentBundleSHA256   string    `json:"current_bundle_sha256,omitempty"`
	ReviewRef             string    `json:"review_ref,omitempty"`
	LastGoodReleaseDigest string    `json:"last_good_release_digest,omitempty"`
	VerificationState     string    `json:"verification_state"`
	VerificationReason    string    `json:"verification_reason,omitempty"`
	EvidenceSHA256        string    `json:"evidence_sha256,omitempty"`
	EvidenceObservedAt    time.Time `json:"evidence_observed_at,omitempty"`
	EvidenceFreshness     string    `json:"evidence_freshness"`
	Available             bool      `json:"available"`
	NextAction            string    `json:"next_action"`
	BlockedReason         string    `json:"blocked_reason,omitempty"`
}

// CloudAcquireReceipt is DM's immutable, operation-bound envelope around the
// exact generated Compute Manager GetAcquireReceipt response.
type CloudAcquireReceipt struct {
	SchemaVersion        int             `json:"schema_version"`
	OperationID          string          `json:"operation_id"`
	ReleaseID            string          `json:"release_id"`
	ProfileID            string          `json:"profile_id"`
	AcquireKey           string          `json:"acquire_idempotency_key"`
	InstanceID           string          `json:"instance_id"`
	TargetManifestSHA256 string          `json:"target_manifest_sha256"`
	SourceFingerprint    string          `json:"source_receipt_fingerprint"`
	PersistedAt          time.Time       `json:"persisted_at"`
	SourceReceipt        json.RawMessage `json:"source_receipt"`
}

// CloudTeardownReceipt is the operation-bound status of a teardown request.
// A refused state records the fail-closed boundary without implying an effect.
type CloudTeardownReceipt struct {
	SchemaVersion                 int             `json:"schema_version"`
	OperationID                   string          `json:"operation_id"`
	ReleaseID                     string          `json:"release_id"`
	ProfileID                     string          `json:"profile_id"`
	TeardownKey                   string          `json:"teardown_idempotency_key"`
	AcquisitionReceiptFingerprint string          `json:"acquisition_receipt_sha256,omitempty"`
	InstanceID                    string          `json:"compute_manager_instance_id,omitempty"`
	Provider                      string          `json:"provider,omitempty"`
	ProviderInstanceID            string          `json:"provider_instance_id,omitempty"`
	TargetManifestSHA256          string          `json:"stored_target_sha256,omitempty"`
	State                         string          `json:"state"`
	Reason                        string          `json:"reason"`
	PersistedAt                   time.Time       `json:"persisted_at"`
	OwnerReceipt                  json.RawMessage `json:"owner_receipt,omitempty"`
}

// CloudLeaseRenewalReceipt binds DM's standing to the immutable CM acquisition
// and, when available, the exact typed CM renewal readback.
type CloudLeaseRenewalReceipt struct {
	SchemaVersion                 int             `json:"schema_version"`
	OperationID                   string          `json:"operation_id"`
	ReleaseID                     string          `json:"release_id"`
	ProfileID                     string          `json:"profile_id"`
	RenewalKey                    string          `json:"renewal_idempotency_key"`
	AcquisitionReceiptFingerprint string          `json:"acquisition_receipt_sha256"`
	InstanceID                    string          `json:"compute_manager_instance_id"`
	Provider                      string          `json:"compute_manager_provider"`
	ProviderInstanceID            string          `json:"compute_manager_provider_instance_id"`
	OldExpiresAt                  time.Time       `json:"old_expires_at"`
	NewExpiresAt                  time.Time       `json:"new_expires_at,omitempty"`
	RequestedUntil                time.Time       `json:"requested_until"`
	QuoteKey                      string          `json:"quote_idempotency_key"`
	QuoteFingerprint              string          `json:"quote_fingerprint"`
	AuthorizationFact             string          `json:"authorization_fact"`
	State                         string          `json:"state"`
	Reason                        string          `json:"reason"`
	PersistedAt                   time.Time       `json:"persisted_at"`
	OwnerReceipt                  json.RawMessage `json:"compute_manager_receipt,omitempty"`
}

// CloudStep is Deployment Manager's durable read model for its Scenario-to-Cloud
// hand-off. The owner operation key and immutable digest bind every retry to
// the same request; receipt is only populated after owner validation.
type CloudStep struct {
	PublicationClosure                      *CloudPublicationClosure `json:"publication_closure,omitempty"`
	OperationID                             string                   `json:"operation_id"`
	Fence                                   uint64                   `json:"fence,omitempty"`
	RequestKey                              string                   `json:"request_key"`
	RequestDigest                           string                   `json:"request_digest"`
	State                                   string                   `json:"state"`
	DeploymentID                            string                   `json:"deployment_id,omitempty"`
	OwnerOperationID                        string                   `json:"owner_operation_id,omitempty"`
	Receipt                                 json.RawMessage          `json:"receipt,omitempty"`
	VerificationReceipt                     json.RawMessage          `json:"verification_receipt,omitempty"`
	VerificationKey                         string                   `json:"verification_key,omitempty"`
	VerificationRequestDigest               string                   `json:"verification_request_digest,omitempty"`
	VerificationState                       string                   `json:"verification_state,omitempty"`
	VerificationAttemptedAt                 *time.Time               `json:"verification_attempted_at,omitempty"`
	RecoveryIdempotencyKey                  string                   `json:"recovery_idempotency_key,omitempty"`
	RecoveryOwnerOperationID                string                   `json:"recovery_owner_operation_id,omitempty"`
	RecoveryState                           string                   `json:"recovery_state,omitempty"`
	RecoveryPreviewRef                      string                   `json:"recovery_preview_ref,omitempty"`
	RecoveryReceipt                         json.RawMessage          `json:"recovery_receipt,omitempty"`
	RecoveryReleaseDigest                   string                   `json:"recovery_release_digest,omitempty"`
	RecoveryReason                          string                   `json:"recovery_reason,omitempty"`
	RecoveryTargetVerificationReceipt       json.RawMessage          `json:"recovery_target_verification_receipt,omitempty"`
	RecoveryTargetVerificationKey           string                   `json:"recovery_target_verification_key,omitempty"`
	RecoveryTargetVerificationRequestDigest string                   `json:"recovery_target_verification_request_digest,omitempty"`
	RecoveryTargetVerificationState         string                   `json:"recovery_target_verification_state,omitempty"`
	RecoveryTargetVerificationAttemptedAt   *time.Time               `json:"recovery_target_verification_attempted_at,omitempty"`
	Reason                                  string                   `json:"reason,omitempty"`
	ManagedDNSState                         string                   `json:"managed_dns_state,omitempty"`
	ManagedDNSReason                        string                   `json:"managed_dns_reason,omitempty"`
	ManagedDNSEvidenceSHA256                string                   `json:"managed_dns_evidence_sha256,omitempty"`
	TargetVerificationReceipt               json.RawMessage          `json:"target_verification_receipt,omitempty"`
	TargetVerificationKey                   string                   `json:"target_verification_key,omitempty"`
	TargetVerificationRequestDigest         string                   `json:"target_verification_request_digest,omitempty"`
	TargetVerificationState                 string                   `json:"target_verification_state,omitempty"`
	TargetVerificationAttemptedAt           *time.Time               `json:"target_verification_attempted_at,omitempty"`
	UpdatedAt                               time.Time                `json:"updated_at"`
}

// CloudVerificationResumer finishes interrupted verification of an existing
// deployment. It must not replay release effects.
type CloudVerificationResumer interface {
	ResumeCloudVerification(context.Context, DeployRequest) (*CloudStep, error)
}

// CloudRecoveryOperation is the exact owner readback DM may attach to a
// failed release. DM only reads this generated S2C operation; it never starts
// one as its service principal.
type CloudRecoveryOperation struct {
	DeploymentID                string
	OperationID                 string
	IdempotencyKey              string
	Action                      string
	Status                      string
	ExpectedCurrentBundleSHA256 string
	LastGoodReleaseDigest       string
	ReleaseDigest               string
	ReviewRef                   string
	PreviewRef                  string
	DataCompatibility           string
	ReceiptJSON                 json.RawMessage
	Error                       string
}

// CloudRecoveryTargetVerificationRequest carries the exact finalized candidate
// selected from the owner-bound recovered release identity. The verifier only
// performs a fresh read-only Test Genie observation; S2C recovery start remains
// a separate human-authorized operation.
type CloudRecoveryTargetVerificationRequest struct {
	OperationID              string
	RecoveryOwnerOperationID string
	ReleaseID                string
	ProfileID                string
	DeploymentID             string
	TargetKey                string
	DestinationDomain        string
	ReleaseDigest            string
	BundleSHA256             string
	CandidateIntent          *CandidateIntentRecord
	Candidate                *CandidateRecord
}

type CloudRecoveryTargetVerifier interface {
	VerifyRecoveredCloudTarget(context.Context, CloudRecoveryTargetVerificationRequest) (*CloudStep, error)
}

type CloudRecoveryOperationReader interface {
	GetCloudRecoveryOperation(context.Context, string, string) (*CloudRecoveryOperation, error)
	FindCloudRecoveryOperation(context.Context, string, string) (*CloudRecoveryOperation, error)
}

// CloudRecoveryIdempotencyKey is deterministic and owned by the DM operation.
// It is made visible before any human starts an S2C recovery.
func CloudRecoveryIdempotencyKey(operationID string) string {
	return "dm-recovery:" + operationID
}

// CloudVerificationIdempotencyKey is stable across process restart and is
// scoped to one canonical release operation.
func CloudVerificationIdempotencyKey(operationID string) string {
	return "dm-cloud-verification:" + operationID
}

// CloudTargetVerificationIdempotencyKey is stable across process restart and
// independently scopes Test Genie target observation to one release operation.
func CloudTargetVerificationIdempotencyKey(operationID string) string {
	return "dm-cloud-target-verification:" + operationID
}

// CloudRecoveryTargetVerificationIdempotencyKey scopes a fresh target journey
// to one human-started recovery operation and survives DM process restart.
func CloudRecoveryTargetVerificationIdempotencyKey(operationID, recoveryOperationID string) string {
	return "dm-cloud-recovery-target-verification:" + operationID + ":" + recoveryOperationID
}

// CloudStepRepository stores and reads the per-operation cloud hand-off.
type CloudStepRepository interface {
	RecordCloudStep(ctx context.Context, step CloudStep) error
	GetCloudStep(ctx context.Context, operationID string) (*CloudStep, error)
}

// OperationSnapshotRepository persists a newly reconciled owner reference
// before any downstream enrollment or deployment step can observe it.
type OperationSnapshotRepository interface {
	UpdateOperationSnapshot(ctx context.Context, operationID string, snapshot json.RawMessage) error
}

// ResumableCloudStepState is true only before DM has advanced beyond the
// cloud deployment hand-off. Once downstream publication starts, replaying
// the full release would risk repeating unrelated effects.
func ResumableCloudStepState(state string) bool {
	switch state {
	case "intent", "deployment_ready", "operation_admitted", "waiting_input", "reconciliation_required", "receipt_verified":
		return true
	default:
		return false
	}
}

// A parked operation already exists at Scenario to Cloud. Missing identity
// must never turn its readback into a new deployment or launch.
func (step *CloudStep) canResumeFor(operationID string) bool {
	if step.State == "waiting_input" {
		return step.OperationID == operationID && step.RequestKey == "dm-cloud:"+operationID &&
			step.OwnerOperationID != "" && step.DeploymentID != ""
	}
	return ResumableCloudStepState(step.State)
}
