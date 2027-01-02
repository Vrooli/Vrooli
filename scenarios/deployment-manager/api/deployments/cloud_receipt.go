package deployments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"deployment-manager/releases"

	"github.com/vrooli/api-core/receiptsigning"
)

// CloudStepProgress describes a durable transition in DM's S2C hand-off.
type CloudStepProgress struct {
	State                    string
	DeploymentID             string
	OwnerOperationID         string
	Reason                   string
	Receipt                  json.RawMessage
	ManagedDNSState          string
	ManagedDNSReason         string
	ManagedDNSEvidenceSHA256 string
}

// CloudReviewIdentity mirrors the readiness review identity for the cloud
// owner: source, artifact, target set, channel and policy version, plus the
// release-bound extras when the review is release-bound.
type CloudReviewIdentity struct {
	ReviewKey             string   `json:"review_key,omitempty"`
	ProfileID             string   `json:"profile_id"`
	CandidateCommit       string   `json:"candidate_commit"`
	ArtifactDigest        string   `json:"artifact_digest"`
	Targets               []string `json:"targets,omitempty"`
	Channel               string   `json:"channel"`
	PolicyVersion         int      `json:"policy_version"`
	CandidateID           string   `json:"candidate_id,omitempty"`
	DestinationRevisionID string   `json:"destination_revision_id,omitempty"`
	AuthorizationEpoch    uint64   `json:"authorization_epoch,omitempty"`
}

// CloudEvidenceCell is one capability-profile cell as the cloud owner
// reports it. Disposition keeps the shared vocabulary (passed, failed,
// skipped, unsupported, unavailable, missing); only "passed" satisfies.
type CloudEvidenceCell struct {
	CaseID        string    `json:"case_id"`
	Lane          string    `json:"lane"`
	Disposition   string    `json:"disposition"`
	Required      bool      `json:"required"`
	RecordID      string    `json:"record_id,omitempty"`
	OperationID   string    `json:"operation_id,omitempty"`
	ObservationID string    `json:"observation_id,omitempty"`
	ReceiptRefs   []string  `json:"receipt_refs,omitempty"`
	ObservedAt    time.Time `json:"observed_at,omitempty"`
	Reason        string    `json:"reason,omitempty"`
}

// CloudEvidenceSummary is the cloud owner's per-cell evaluation of one
// release on one target. DM consumes the dispositions; it never recomputes
// them and never treats an absent summary as a pass.
type CloudEvidenceSummary struct {
	SchemaVersion string              `json:"schema_version"`
	ProfileID     string              `json:"profile_id"`
	ReleaseDigest string              `json:"release_digest"`
	TargetKey     string              `json:"target_key"`
	Cells         []CloudEvidenceCell `json:"cells"`
	RequiredCells int                 `json:"required_cells"`
	Passed        bool                `json:"passed"`
	BlockingCells []string            `json:"blocking_cells,omitempty"`
	ProducerRef   string              `json:"producer_ref"`
	EvaluatedAt   time.Time           `json:"evaluated_at"`
}

// The durable publication and the transport decode the same owner fields.
type CloudPublication = releases.CloudPublication
type CloudTargetReceipt = releases.CloudTargetReceipt

// CloudDeploymentReceipt is the durable external-effect proof returned by
// scenario-to-cloud. A deployment record or an HTTP 202 is not sufficient.
type CloudDeploymentReceipt struct {
	SchemaVersion      int    `json:"schema_version"`
	DeploymentID       string `json:"deployment_id"`
	ScenarioID         string `json:"scenario_id"`
	ScenarioVersion    string `json:"scenario_version"`
	TargetKind         string `json:"target_kind"`
	DestinationID      string `json:"destination_id"`
	DestinationHost    string `json:"destination_host"`
	DestinationWorkdir string `json:"destination_workdir"`
	DestinationDomain  string `json:"destination_domain"`
	BundleSHA256       string `json:"bundle_sha256"`
	// ReleaseDigest, ConfigurationDigest, TargetKey and OperationID bind the
	// receipt to the immutable release, the exact target and the producing
	// operation. ProducerRef is the emitting service principal.
	ReleaseDigest       string          `json:"release_digest,omitempty"`
	ConfigurationDigest string          `json:"configuration_digest,omitempty"`
	TargetKey           string          `json:"target_key"`
	OperationID         string          `json:"operation_id,omitempty"`
	Outcome             string          `json:"outcome"`
	Health              string          `json:"health"`
	ExternalReceipt     string          `json:"external_receipt"`
	ObservedAt          time.Time       `json:"observed_at"`
	ProducerRef         string          `json:"producer_ref"`
	Signature           json.RawMessage `json:"signature,omitempty"`
	// Evidence and Publication are read from the owner after the receipt
	// validates. They are not part of the receipt bytes.
	Evidence    *CloudEvidenceSummary `json:"-"`
	Publication *CloudPublication     `json:"-"`
}

// CanonicalJSON returns the exact payload scenario-to-cloud signs: the
// receipt fields with the signature removed and JSON object keys normalized.
// The wire signature remains raw JSON so this package does not couple its
// transport model to the producer's signing implementation.
func (r CloudDeploymentReceipt) CanonicalJSON() ([]byte, error) {
	r.Signature = nil
	r.Evidence, r.Publication = nil, nil
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, err
	}
	return json.Marshal(generic)
}

// VerifySignature independently verifies the producer attestation. An
// unsigned receipt is never considered an acceptable deployment proof.
func (r CloudDeploymentReceipt) VerifySignature(ctx context.Context, verifier receiptsigning.ReceiptSigner) error {
	if len(bytes.TrimSpace(r.Signature)) == 0 {
		return fmt.Errorf("receipt carries no producer signature")
	}
	if verifier == nil {
		return fmt.Errorf("receipt verifier is unavailable")
	}
	var envelope receiptsigning.SignatureEnvelope
	if err := json.Unmarshal(r.Signature, &envelope); err != nil {
		return fmt.Errorf("decode receipt signature: %w", err)
	}
	if err := envelope.Validate(); err != nil {
		return fmt.Errorf("invalid receipt signature envelope: %w", err)
	}
	if envelope.Purpose != receiptsigning.PurposeCloudEvidenceReceipt {
		return fmt.Errorf("receipt signature purpose %q is not %q", envelope.Purpose, receiptsigning.PurposeCloudEvidenceReceipt)
	}
	canonical, err := r.CanonicalJSON()
	if err != nil {
		return err
	}
	return verifier.Verify(ctx, envelope, canonical)
}

// cloudReceiptProducerRef is the only producer DM accepts a cloud receipt from.
const cloudReceiptProducerRef = "scenario-to-cloud"

// cloudReceiptMaxAge bounds a receipt's observed_at against the DM clock. A
// deployment run lasts minutes; a receipt observed hours ago describes some
// earlier effect and must be re-observed.
const cloudReceiptMaxAge = 2 * time.Hour

var errExpiredCloudReceipt = errors.New("receipt is older than the observation policy")

// cloudReceiptNow is the DM clock used for receipt freshness (tests pin it).
var cloudReceiptNow = func() time.Time { return time.Now().UTC() }

func (r CloudDeploymentReceipt) healthyEffect() bool {
	return r.SchemaVersion == 1 && strings.TrimSpace(r.TargetKind) == "vps" &&
		strings.TrimSpace(r.Outcome) == "deployed" && strings.TrimSpace(r.Health) == "healthy" &&
		!r.ObservedAt.IsZero() && cloudFieldsPresent(r.ScenarioID, r.DestinationID, r.DestinationHost,
		r.DestinationWorkdir, r.DestinationDomain, r.BundleSHA256, r.ExternalReceipt)
}

func (r CloudDeploymentReceipt) matchesDeployment(id string, request *CloudDeploymentRequest) bool {
	scenario := cloudManifestScenario(request.Manifest)
	return r.DeploymentID == id && (scenario == "" || r.ScenarioID == scenario) &&
		(strings.TrimSpace(request.BundleSHA256) == "" || sameCloudDigest(r.BundleSHA256, request.BundleSHA256))
}

func sameCloudDigest(a, b string) bool {
	return strings.EqualFold(strings.TrimPrefix(a, "sha256:"), strings.TrimPrefix(b, "sha256:"))
}

// validateCloudReceipt refuses forged, mismatched or stale receipts: the
// producer must be the cloud service principal, the receipt must be bound to
// the deployment, the bundle and (when known) the release the caller asked
// for, must name its target, and must have been observed within policy.
func validateCloudReceipt(receipt CloudDeploymentReceipt, expectedID string, request *CloudDeploymentRequest) error {
	if !receipt.healthyEffect() || !receipt.matchesDeployment(expectedID, request) {
		return fmt.Errorf("cloud deployment %s returned an incomplete or unhealthy receipt", expectedID)
	}
	if receipt.ProducerRef != cloudReceiptProducerRef {
		return fmt.Errorf("cloud deployment %s receipt producer %q is not the cloud service principal", expectedID, receipt.ProducerRef)
	}
	if request.TargetID != "" && request.TargetID != receipt.TargetKey {
		return fmt.Errorf("cloud deployment %s receipt names a different target than the reviewed destination", expectedID)
	}
	if strings.TrimSpace(receipt.TargetKey) == "" {
		return fmt.Errorf("cloud deployment %s receipt names no target", expectedID)
	}
	if expected := strings.TrimPrefix(strings.TrimSpace(request.ExpectedReleaseDigest), "sha256:"); expected != "" && !strings.EqualFold(strings.TrimPrefix(receipt.ReleaseDigest, "sha256:"), expected) {
		return fmt.Errorf("cloud deployment %s receipt is bound to release %q, expected %q", expectedID, receipt.ReleaseDigest, request.ExpectedReleaseDigest)
	}
	if age := cloudReceiptNow().Sub(receipt.ObservedAt.UTC()); age > cloudReceiptMaxAge {
		return fmt.Errorf("cloud deployment %s observed %s ago (limit %s): %w", expectedID, age.Round(time.Second), cloudReceiptMaxAge, errExpiredCloudReceipt)
	}
	return nil
}

// checkCloudEvidence is the promotion gate over the owner's evidence: every
// required cell must be passed for the exact release and target the receipt
// names. Missing evidence refuses; evidence for another release or target
// is incompatible; dispositions other than passed keep their own word.
func checkCloudEvidence(receipt *CloudDeploymentReceipt) error {
	if receipt == nil {
		return fmt.Errorf("cloud receipt is required")
	}
	summary := receipt.Evidence
	if summary == nil {
		return fmt.Errorf("cloud evidence for release %q is unavailable; promotion refused", receipt.ReleaseDigest)
	}
	if summary.ProducerRef != cloudReceiptProducerRef {
		return fmt.Errorf("cloud evidence producer %q is not the cloud service principal", summary.ProducerRef)
	}
	if receipt.ReleaseDigest != "" && !sameCloudDigest(summary.ReleaseDigest, receipt.ReleaseDigest) {
		return fmt.Errorf("cloud evidence is for release %q, receipt is for %q: incompatible", summary.ReleaseDigest, receipt.ReleaseDigest)
	}
	if summary.TargetKey != "" && receipt.TargetKey != "" && summary.TargetKey != receipt.TargetKey {
		return fmt.Errorf("cloud evidence is for target %q, receipt is for %q: incompatible", summary.TargetKey, receipt.TargetKey)
	}
	return summary.checkRequiredCells()
}

func (summary *CloudEvidenceSummary) checkRequiredCells() error {
	if summary.RequiredCells == 0 {
		return fmt.Errorf("cloud evidence declares no required cells; promotion refused")
	}
	if !summary.Passed || len(summary.BlockingCells) > 0 {
		blocking := summary.BlockingCells
		if len(blocking) == 0 {
			for _, cell := range summary.Cells {
				if cell.Disposition != "passed" {
					blocking = append(blocking, cell.CaseID+"/"+cell.Lane+"="+cell.Disposition)
				}
			}
		}
		return fmt.Errorf("cloud evidence has %d required cell(s) not passed: %s", len(blocking), strings.Join(blocking, ", "))
	}
	for _, cell := range summary.Cells {
		if cell.Required && cell.Disposition != "passed" {
			return fmt.Errorf("cloud evidence cell %s/%s is %s", cell.CaseID, cell.Lane, cell.Disposition)
		}
	}
	return nil
}
