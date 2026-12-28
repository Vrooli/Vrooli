package deployments

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// CloudHealthClient checks the health of one exact cloud deployment for the
// orchestrator. The deploy pipeline uses it to refuse promotion when the
// deployment is not proven healthy, current and running the expected release.
// Health interpretation lives in cloud_health.go; nothing else in DM may
// decide "healthy" from a cloud response.
type CloudHealthClient interface {
	CheckDeploymentHealth(ctx context.Context, request DeploymentHealthRequest) (*CloudHealthResult, error)
}

// CloudDeploymentRequest is the deployment intent DM passes to
// scenario-to-cloud. Secrets are intentionally absent: scenario-to-cloud and
// its credential owner resolve those values at the deployment boundary.
type CloudDeploymentRequest struct {
	StagingOperationID   string
	RequestKey           string
	ExistingDeploymentID string
	ExistingOperationID  string
	// DeploymentCreatedForThisRelease is reconstructed from the durable DM
	// start request. It allows a greenfield operation to resume its original
	// create/execute path after the deployment identity has been persisted.
	DeploymentCreatedForThisRelease bool
	OnProgress                      func(CloudStepProgress) error
	Name                            string
	Manifest                        json.RawMessage
	BundlePath                      string
	BundleSHA256                    string
	BundleSizeBytes                 int64
	RunPreflight                    bool
	// ReviewedPlanDigest is the exact digest shown in the approved readiness
	// review. Existing-target updates must apply this digest through S2C's
	// plan/apply endpoint, which recompiles and refuses stale state.
	ReviewedPlanDigest           string
	CandidateReleaseDigest       string
	CandidateSourceRevision      string
	TargetID                     string
	DataCompatibility            string
	ExpectedTargetFingerprint    string
	ExpectedDeploymentFence      uint64
	ExpectedCurrentBundleSHA256  string
	ExpectedCurrentReleaseDigest string
	// ExpectedReleaseDigest binds the receipt to one immutable release when
	// the caller knows it; empty accepts whichever release the bundle maps to.
	ExpectedReleaseDigest string
	// Review binds the local deployment intent and identifies the approved
	// candidate for reviewed updates. DM remains the approval authority.
	Review *CloudReviewIdentity
}

// CloudDeploymentUpdatePreviewRequest identifies one proposed update against
// an existing S2C deployment. ManifestJSON and bundle facts are sent to S2C's
// read-only preview compiler; this does not authorize or start an operation.
type CloudDeploymentUpdatePreviewRequest struct {
	DeploymentID             string
	TargetID                 string
	CandidateID              string
	CandidateReleaseDigest   string
	CandidateSourceRevision  string
	ManifestJSON             string
	CandidateBundleSHA256    string
	CandidateBundleSizeBytes int64
	CandidateBundlePath      string
	DataCompatibility        string
}

// CloudDeploymentUpdatePreview is the exact typed preview returned by S2C.
// PreviewJSON is owner-produced plan detail; DM does not reinterpret it.
type CloudDeploymentUpdatePreview struct {
	SchemaVersion               string    `json:"schema_version"`
	DeploymentID                string    `json:"deployment_id"`
	TargetID                    string    `json:"target_id"`
	TargetFingerprint           string    `json:"target_fingerprint"`
	DeploymentFence             uint64    `json:"deployment_fence"`
	CurrentBundleSHA256         string    `json:"current_bundle_sha256"`
	CurrentReleaseDigest        string    `json:"current_release_digest"`
	CandidateID                 string    `json:"candidate_id"`
	CandidateReleaseDigest      string    `json:"candidate_release_digest,omitempty"`
	CandidateSourceRevision     string    `json:"candidate_source_revision,omitempty"`
	CandidateSourceDirty        bool      `json:"candidate_source_dirty"`
	CandidateReleaseTrustMode   string    `json:"candidate_release_trust_mode,omitempty"`
	CandidateReleaseSignerKeyID string    `json:"candidate_release_signer_key_id,omitempty"`
	CandidateManifestDigest     string    `json:"candidate_manifest_digest"`
	CandidateBundleSHA256       string    `json:"candidate_bundle_sha256"`
	CandidateBundleSizeBytes    int64     `json:"candidate_bundle_size_bytes"`
	PlanDigest                  string    `json:"plan_digest"`
	PreviewJSON                 string    `json:"preview_json"`
	ChangeSummary               string    `json:"change_summary"`
	DataEffects                 []string  `json:"data_effects"`
	DowntimeSummary             string    `json:"downtime_summary"`
	RecoverySummary             string    `json:"recovery_summary"`
	DataCompatibility           string    `json:"data_compatibility"`
	DataCompatibilityEvidence   string    `json:"data_compatibility_evidence"`
	CurrentDeploymentObservedAt time.Time `json:"current_deployment_observed_at"`
}

type CloudDeploymentUpdateAdmission struct {
	DeploymentID           string
	OperationID            string
	CandidateID            string
	CandidateReleaseDigest string
	TargetID               string
	TargetFingerprint      string
	DeploymentFence        uint64
	PlanDigest             string
	RequestKey             string
	State                  string
	Replayed               bool
}

// CloudImmutableCandidate is the safe identity projection for a clean S2C
// release whose source matches the DM candidate revision.
type CloudImmutableCandidate struct {
	SourceSnapshot string `json:"source_snapshot,omitempty"`
	ScenarioID     string `json:"scenario_id,omitempty"`
	ReleaseDigest  string `json:"release_digest"`
	SourceCommit   string `json:"source_commit"`
	Complete       bool   `json:"complete"`
	BuiltAt        string `json:"built_at,omitempty"`
	BundleSHA256   string `json:"bundle_sha256,omitempty"`
	GOOS           string `json:"goos,omitempty"`
	GOARCH         string `json:"goarch,omitempty"`
}

type CloudImmutableCandidateReader interface {
	ListCleanCandidates(context.Context, string) ([]CloudImmutableCandidate, error)
}

// CloudDeploymentOption is a minimal exact-target projection from S2C. It
// intentionally omits mutable SSH locator details other than the owner-issued
// target key required to bind an update preview.
type CloudDeploymentOption struct {
	instanceID           string     // Local correlation only. Never expose the provider binding in the picker.
	RetiredByOperationID string     `json:"retired_by_operation_id,omitempty"`
	DeploymentID         string     `json:"deployment_id"`
	ScenarioID           string     `json:"scenario_id"`
	Environment          string     `json:"environment"`
	TargetID             string     `json:"target_id"`
	Name                 string     `json:"name,omitempty"`
	Status               string     `json:"status"`
	Domain               string     `json:"domain,omitempty"`
	LastDeployed         *time.Time `json:"last_deployed_at,omitempty"`
}

type CloudDeploymentReader interface {
	ListScenarioDeployments(context.Context, string) ([]CloudDeploymentOption, error)
}

type CloudImmutableCandidateBuildRequest struct {
	SourceCommit string `json:"source_commit"`
	ScenarioID   string `json:"scenario_id"`
	GOOS         string `json:"goos"`
	GOARCH       string `json:"goarch"`
}

type CloudImmutableCandidateBuilder interface {
	BuildCandidateRelease(context.Context, CloudImmutableCandidateBuildRequest) (CloudImmutableCandidate, error)
}

// CloudDeploymentClient owns only the typed handoff. scenario-to-cloud owns
// VPS setup, SSH, secrets, deployment state, recovery, and the receipt.
type CloudDeploymentClient interface {
	DeployCloud(ctx context.Context, request *CloudDeploymentRequest) (*CloudDeploymentReceipt, error)
}

type CloudRecoveryRequest struct {
	DeploymentID      string
	Action            string
	ExpectedBundleSHA string
	RepairBundleSHA   string
	DataCompatibility string
	IdempotencyKey    string
	Confirmation      string
	DryRun            bool
	// ReviewKey and ReleaseDigest bind the recovery to the governed release;
	// PreviewRef is the dry-run reference the owner issued and requires
	// before it performs the effect.
	ReviewKey     string
	ReleaseDigest string
	PreviewRef    string
}

type CloudRecoveryReceipt struct {
	SchemaVersion   int       `json:"schema_version"`
	DeploymentID    string    `json:"deployment_id"`
	OperationID     string    `json:"operation_id,omitempty"`
	Action          string    `json:"action"`
	Outcome         string    `json:"outcome"`
	Health          string    `json:"health"`
	BundleSHA256    string    `json:"bundle_sha256,omitempty"`
	ExternalReceipt string    `json:"external_receipt"`
	ObservedAt      time.Time `json:"observed_at"`
	DryRun          bool      `json:"dry_run"`
	Error           string    `json:"error,omitempty"`
	// PreviewRef is the dry-run reference; execution must present it.
	PreviewRef    string `json:"preview_ref,omitempty"`
	ReleaseDigest string `json:"release_digest,omitempty"`
	// ReviewKey and RouteKind are the binding and route the owner recorded.
	ReviewKey string `json:"review_key,omitempty"`
	RouteKind string `json:"route_kind,omitempty"`
}

type CloudRecoveryClient interface {
	RecoverCloud(ctx context.Context, request *CloudRecoveryRequest) (*CloudRecoveryReceipt, error)
}

// cloudFieldsPresent checks required wire fields without changing any value
// used for exact identity comparisons.
func cloudFieldsPresent(fields ...string) bool {
	for _, value := range fields {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return true
}
