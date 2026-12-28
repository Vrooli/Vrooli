package releases

import (
	"bytes"
	"context"
	"deployment-manager/profiles"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// ErrCloudAcquireUnsent means the adapter stopped before dispatch. A receipt
// lookup on a previous order cannot establish that the order was never sent.
var ErrCloudAcquireUnsent = fmt.Errorf("could not reach Compute Manager before ordering")
var ErrCloudAcquireAmbiguous = fmt.Errorf("Compute Manager acquire outcome is ambiguous")
var ErrCloudEnrollmentAmbiguous = fmt.Errorf("Compute Manager enrollment outcome is ambiguous")
var ErrCloudEnrollmentPending = fmt.Errorf("Compute Manager enrollment is still pending")
var ErrCloudEnrollmentInProgress = fmt.Errorf("Compute Manager enrollment is in progress")

const (
	CloudA2ProfileID       = profiles.CloudStagingProfile
	CloudA2Provider        = "hetzner"
	CloudA2Size            = "cx23"
	CloudA2CapCurrency     = "USD"
	CloudA2CapMonthlyMinor = int64(709)
	CloudA2CapTaxBasis     = "pre-tax"
	CloudA2LifetimeSeconds = int64(3600)
)

// CloudAcquirePlan is the immutable DM-owned projection of the approved
// profile policy. It is snapshotted before Compute Manager is contacted and is
// restored on replay instead of rebuilding effect arguments from defaults.
type CloudAcquirePlan struct {
	ProfileID             string `json:"profile_id"`
	Provider              string `json:"provider"`
	Region                string `json:"region"`
	Size                  string `json:"size"`
	LifetimeSeconds       int64  `json:"lifetime_seconds"`
	AcquireIdempotencyKey string `json:"acquire_idempotency_key"`
	QuoteIdempotencyKey   string `json:"quote_idempotency_key"`
	CapCurrency           string `json:"cap_currency"`
	CapMonthlyMinor       int64  `json:"cap_monthly_minor"`
	CapTaxBasis           string `json:"cap_tax_basis"`
}

func canonicalCloudAcquirePlan(profileID, region, key string) (CloudAcquirePlan, error) {
	profileID = strings.TrimSpace(profileID)
	region = strings.ToLower(strings.TrimSpace(region))
	key = strings.TrimSpace(key)
	if profileID != CloudA2ProfileID || (region != "nbg1" && region != "fsn1") || key == "" {
		return CloudAcquirePlan{}, fmt.Errorf("profile, approved A2 region, and stable acquisition key are required")
	}
	return CloudAcquirePlan{
		ProfileID: profileID, Provider: CloudA2Provider, Region: region, Size: CloudA2Size, LifetimeSeconds: CloudA2LifetimeSeconds,
		AcquireIdempotencyKey: key, QuoteIdempotencyKey: key,
		CapCurrency: CloudA2CapCurrency, CapMonthlyMinor: CloudA2CapMonthlyMinor, CapTaxBasis: CloudA2CapTaxBasis,
	}, nil
}

// A2CloudAcquirePlan returns the exact immutable acquisition policy used by
// DM's approved staging profile. Compute Manager consumers use the same value
// when validating provider request and readback facts.
func A2CloudAcquirePlan(region, key string) (CloudAcquirePlan, error) {
	return canonicalCloudAcquirePlan(CloudA2ProfileID, region, key)
}

func cloneCloudAcquirePlan(value *CloudAcquirePlan) *CloudAcquirePlan {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func validateCloudAcquirePlan(plan *CloudAcquirePlan, profileID, region, acquireKey, quoteKey string) error {
	if plan == nil {
		return fmt.Errorf("durable Compute Manager acquisition plan is missing")
	}
	want, err := canonicalCloudAcquirePlan(profileID, region, acquireKey)
	if err != nil {
		return err
	}
	if *plan != want || strings.TrimSpace(quoteKey) != want.QuoteIdempotencyKey {
		return fmt.Errorf("durable Compute Manager acquisition plan differs from the approved profile policy or stored quote key")
	}
	return nil
}

type releaseCloudTarget struct {
	Target struct {
		Type string `json:"type"`
		VPS  struct {
			ComputeManagerInstanceID string `json:"compute_manager_instance_id"`
		} `json:"vps"`
	} `json:"target"`
}

// validateCloudComputeRequest refuses a cloud release before durable inserts
// or orchestrator work unless the request binds an admitted Compute Manager
// quote and exact manager-owned instance into its S2C manifest.
func (h *Handler) validateCloudComputeRequest(ctx context.Context, profileID string, request StartRequest) error {
	if request.CloudAcquireCompute {
		if request.CloudExistingDeploymentID != "" {
			return fmt.Errorf("an existing deployment cannot acquire a second server")
		}
		return validateCloudAcquireRequest(profileID, request)
	}
	if strings.TrimSpace(request.CloudAcquireRegion) != "" {
		return fmt.Errorf("cloud acquire region is only valid with cloud_acquire_compute")
	}
	if len(bytes.TrimSpace(request.CloudManifest)) == 0 {
		if request.CloudSpendQuoteIdempotencyKey != "" || request.CloudComputeManagerInstanceID != "" {
			return fmt.Errorf("Compute Manager quote and instance references require a cloud deployment manifest")
		}
		return nil
	}
	if profileID != CloudA2ProfileID {
		return fmt.Errorf("cloud release profile %q has no configured quote and spend ceiling policy", profileID)
	}
	return h.validateExistingCompute(ctx, request)
}

func (h *Handler) validateExistingCompute(ctx context.Context, request StartRequest) error {
	quoteKey := strings.TrimSpace(request.CloudSpendQuoteIdempotencyKey)
	instanceID := strings.TrimSpace(request.CloudComputeManagerInstanceID)
	if quoteKey == "" {
		return fmt.Errorf("Compute Manager spend quote/admission reference is required before cloud deployment")
	}
	if instanceID == "" {
		return fmt.Errorf("Compute Manager instance reference is required before cloud deployment")
	}
	var manifest releaseCloudTarget
	if err := json.Unmarshal(request.CloudManifest, &manifest); err != nil {
		return fmt.Errorf("cloud deployment manifest is invalid: %w", err)
	}
	if strings.TrimSpace(manifest.Target.VPS.ComputeManagerInstanceID) != instanceID {
		return fmt.Errorf("cloud manifest Compute Manager instance reference does not match the durable operation reference")
	}
	if h.cloudComputeAdmission == nil {
		return fmt.Errorf("Compute Manager quote and target verification is unavailable; cloud deployment remains blocked")
	}
	if err := h.cloudComputeAdmission.VerifyCloudComputeAdmission(ctx, quoteKey, instanceID); err != nil {
		return fmt.Errorf("Compute Manager quote or instance is not ready: %w", err)
	}
	return nil
}

func validateCloudAcquireRequest(profileID string, request StartRequest) error {
	if profileID != CloudA2ProfileID {
		return fmt.Errorf("cloud acquire profile %q has no configured spend policy", profileID)
	}
	if strings.TrimSpace(request.IdempotencyKey) == "" {
		return fmt.Errorf("cloud acquire requires a stable release idempotency key")
	}
	region := strings.ToLower(strings.TrimSpace(request.CloudAcquireRegion))
	if region != "nbg1" && region != "fsn1" {
		return fmt.Errorf("A2 acquire permits only NBG1 or FSN1")
	}
	if request.CloudComputeManagerInstanceID != "" || request.CloudSpendQuoteIdempotencyKey != "" {
		return fmt.Errorf("acquire intent cannot be combined with an existing quote or instance reference")
	}
	if len(bytes.TrimSpace(request.CloudManifest)) == 0 {
		return fmt.Errorf("cloud acquire requires a deployment manifest to receive the exact Compute Manager target")
	}
	return validateAcquireManifest(request)
}

func validateAcquireManifest(request StartRequest) error {
	var manifest struct {
		releaseCloudTarget
		Environment string `json:"environment"`
		Scenario    struct {
			ID string `json:"id"`
		} `json:"scenario"`
		Edge struct {
			Domain string `json:"domain"`
		} `json:"edge"`
	}
	if err := json.Unmarshal(request.CloudManifest, &manifest); err != nil {
		return fmt.Errorf("cloud deployment manifest is invalid: %w", err)
	}
	if strings.TrimSpace(manifest.Scenario.ID) != "web-console" || strings.TrimSpace(manifest.Environment) != "staging" || strings.TrimSpace(manifest.Edge.Domain) != "staging.vrooli.com" {
		return fmt.Errorf("A2 acquire manifest must target Web Console staging at staging.vrooli.com")
	}
	if strings.TrimSpace(manifest.Target.Type) != "vps" {
		return fmt.Errorf("A2 acquire manifest must declare a VPS target")
	}
	if strings.TrimSpace(manifest.Target.VPS.ComputeManagerInstanceID) != "" {
		return fmt.Errorf("cloud acquire manifest must not preselect a Compute Manager instance")
	}
	return nil
}

func bindCloudManifestInstance(raw json.RawMessage, instanceID string) (json.RawMessage, error) {
	var manifest map[string]interface{}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("cloud deployment manifest is invalid: %w", err)
	}
	target, ok := manifest["target"].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("cloud deployment manifest target is missing")
	}
	vps, ok := target["vps"].(map[string]interface{})
	if !ok {
		vps = map[string]interface{}{}
		target["vps"] = vps
	}
	if existing := strings.TrimSpace(fmt.Sprint(vps["compute_manager_instance_id"])); existing != "" && existing != "<nil>" && existing != instanceID {
		return nil, fmt.Errorf("cloud manifest already binds a different Compute Manager target")
	}
	vps["compute_manager_instance_id"] = instanceID
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("encode cloud manifest with acquired target: %w", err)
	}
	return encoded, nil
}

func sameCloudOperationRequest(snapshot json.RawMessage, request StartRequest) bool {
	var previous durableDeployRequest
	if len(snapshot) == 0 || json.Unmarshal(snapshot, &previous) != nil {
		return false
	}
	return previous.matchesCloudRequest(request)
}

func (previous durableDeployRequest) matchesCloudRequest(request StartRequest) bool {
	if !previous.matchesRequestedBundle(request) {
		return false
	}
	if previous.CloudQualificationReceiptID != request.CloudQualificationReceiptID || previous.CloudAcquireCompute != request.CloudAcquireCompute || previous.CloudAcquireRegion != request.CloudAcquireRegion {
		return false
	}
	if previous.CloudReviewedPlanDigest != request.CloudReviewedPlanDigest || previous.CloudExistingDeploymentID != request.CloudExistingDeploymentID || previous.CloudDataCompatibility != request.CloudDataCompatibility || previous.CloudRunPreflight != request.CloudRunPreflight {
		return false
	}
	if request.CloudAcquireCompute {
		if request.CloudSpendQuoteIdempotencyKey != "" || request.CloudComputeManagerInstanceID != "" || request.CloudTargetID != "" || previous.CloudBundleSHA256 != request.CloudBundleSHA256 || previous.CloudDeploymentName != request.CloudDeploymentName || request.CloudBundlePath != "" || request.CloudBundleSizeBytes != 0 {
			return false
		}
		manifest := request.CloudManifest
		if previous.CloudComputeManagerInstanceID != "" {
			if validateAcquireManifest(request) != nil {
				return false
			}
			bound, err := bindCloudManifestInstance(manifest, previous.CloudComputeManagerInstanceID)
			if err != nil {
				return false
			}
			manifest = bound
		}
		return bytes.Equal(bytes.TrimSpace(previous.CloudManifest), bytes.TrimSpace(manifest))
	}
	return previous.CloudTargetID == request.CloudTargetID && previous.CloudSpendQuoteIdempotencyKey == request.CloudSpendQuoteIdempotencyKey &&
		previous.CloudComputeManagerInstanceID == request.CloudComputeManagerInstanceID &&
		bytes.Equal(bytes.TrimSpace(previous.CloudManifest), bytes.TrimSpace(request.CloudManifest))
}

// A reviewed update fills omitted fields from the signed preview. Do not
// let explicit overrides reuse the operation belonging to that preview.
func (previous durableDeployRequest) matchesRequestedBundle(r StartRequest) bool {
	if previous.CloudAcquireCompute {
		// Only the staging owner may add the signed intent's source fields.
		return r.CloudCandidateReleaseDigest == "" && r.CloudCandidateSourceRevision == ""
	}
	if previous.CloudBundlePath != r.CloudBundlePath || previous.CloudDeploymentName != r.CloudDeploymentName {
		return false
	}
	fromPreview := previous.CloudExistingDeploymentID != ""
	return (previous.CloudBundleSHA256 == r.CloudBundleSHA256 || fromPreview && r.CloudBundleSHA256 == "") &&
		(previous.CloudBundleSizeBytes == r.CloudBundleSizeBytes || fromPreview && r.CloudBundleSizeBytes == 0) &&
		(previous.CloudCandidateSourceRevision == r.CloudCandidateSourceRevision || fromPreview && r.CloudCandidateSourceRevision == "") &&
		(previous.CloudCandidateReleaseDigest == r.CloudCandidateReleaseDigest || fromPreview && r.CloudCandidateReleaseDigest == "")
}

// validateCloudUpdateReview requires an exact owner-produced readiness preview
// whenever a release request names a prior S2C deployment or carries any
// candidate update binding. The owner still rechecks the digest at apply time.
func validateCloudUpdateReview(request StartRequest, review *ReadinessApproval) error {
	deploymentID := strings.TrimSpace(request.CloudExistingDeploymentID)
	targetID := strings.TrimSpace(request.CloudTargetID)
	planDigest := strings.TrimSpace(request.CloudReviewedPlanDigest)
	dataCompatibility := strings.TrimSpace(request.CloudDataCompatibility)
	preview := (*CloudUpdatePreview)(nil)
	if review != nil {
		preview = review.CloudUpdatePreview
	}
	if deploymentID == "" && targetID == "" && planDigest == "" && dataCompatibility == "" {
		if strings.TrimSpace(request.CloudCandidateReleaseDigest) != "" {
			return fmt.Errorf("candidate release digest requires an approved existing-cloud update preview")
		}
		if preview != nil {
			return fmt.Errorf("approved review contains an existing-cloud update preview; release request must carry its exact deployment, target, and plan digest")
		}
		return nil
	}
	return validatePreviewIdentity(request, preview, deploymentID, targetID, planDigest, dataCompatibility)
}

func validatePreviewIdentity(request StartRequest, preview *CloudUpdatePreview, deploymentID, targetID, planDigest, dataCompatibility string) error {
	if slices.Contains([]string{deploymentID, targetID, planDigest, dataCompatibility}, "") {
		return fmt.Errorf("existing-cloud update requires deployment id, target id, data-compatibility declaration, and reviewed plan digest")
	}
	// An existing target may use the manifest in the immutable release.
	// S2C verifies the bytes, resolves that manifest and rechecks the target
	// and fence at apply. No caller-provided locator or new spend is involved.
	if len(bytes.TrimSpace(request.CloudManifest)) == 0 {
		if request.CloudAcquireCompute || request.CloudBundlePath != "" || request.CloudComputeManagerInstanceID != "" || request.CloudSpendQuoteIdempotencyKey != "" || !request.CloudRunPreflight || strings.TrimSpace(request.IdempotencyKey) == "" {
			return fmt.Errorf("a stored cloud release requires preflight and a stable key, with no machine or bundle override")
		}
		if preview == nil || preview.CandidateSourceDirty || preview.CandidateSourceRevision != request.GitCommitHash || preview.CandidateManifestDigest == "" || preview.CandidateBundleSHA256 == "" || preview.CandidateBundleSizeBytes <= 0 || preview.DeploymentFence == 0 || preview.TargetFingerprint == "" || preview.CurrentBundleSHA256 == "" || preview.CurrentReleaseDigest == "" {
			return fmt.Errorf("the approved preview must bind the clean source, manifest, bundle and current target baseline")
		}
	}
	if preview == nil {
		return fmt.Errorf("approved readiness review has no owner-produced existing-cloud update preview")
	}
	if preview.DeploymentID != deploymentID || preview.TargetID != targetID || preview.CandidateID != request.CandidateID || preview.PlanDigest != planDigest {
		return fmt.Errorf("existing-cloud update request does not match the approved preview identity")
	}
	return validatePreviewCandidate(request, preview, dataCompatibility)
}

func validatePreviewCandidate(request StartRequest, preview *CloudUpdatePreview, dataCompatibility string) error {
	if strings.TrimSpace(preview.CandidateReleaseDigest) == "" || (request.CloudCandidateReleaseDigest != "" && request.CloudCandidateReleaseDigest != preview.CandidateReleaseDigest) {
		return fmt.Errorf("candidate_release_digest does not match the approved S2C release reference")
	}
	if strings.TrimSpace(preview.CandidateSourceRevision) == "" || (request.CloudCandidateSourceRevision != "" && request.CloudCandidateSourceRevision != preview.CandidateSourceRevision) {
		return fmt.Errorf("candidate_source_revision does not match the approved candidate identity")
	}
	return validatePreviewBundle(request, preview, dataCompatibility)
}

func validatePreviewBundle(request StartRequest, preview *CloudUpdatePreview, dataCompatibility string) error {
	if (request.CloudBundleSHA256 != "" && !sameCloudDigest(preview.CandidateBundleSHA256, request.CloudBundleSHA256)) || (request.CloudBundleSizeBytes > 0 && preview.CandidateBundleSizeBytes != request.CloudBundleSizeBytes) {
		return fmt.Errorf("existing-cloud candidate bundle does not match the approved preview")
	}
	if preview.DataCompatibility != dataCompatibility {
		return fmt.Errorf("data-compatibility declaration does not match the approved preview")
	}
	return nil
}

func sameCloudDigest(left, right string) bool {
	left = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(left)), "sha256:")
	right = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(right)), "sha256:")
	return left != "" && left == right
}
