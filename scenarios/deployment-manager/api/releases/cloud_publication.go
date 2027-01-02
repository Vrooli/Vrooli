package releases

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
)

// StandaloneCloud distinguishes an owner deployment from a desktop publication
// that also has a cloud prerequisite. Both use signed candidate platforms.
func (req DeployRequest) StandaloneCloud() bool {
	return req.CloudAcquireCompute || req.CloudExistingDeploymentID != "" && len(req.CloudManifest) == 0
}

// MatchesCloudDeployment checks an existing server or the deployment
// assigned to the original order. An order revision has no server ID yet.
func (release *Release) MatchesCloudDeployment(destination *DestinationRevisionRecord) bool {
	if destination == nil || destination.ID != release.DestinationRevisionID || destination.Revision.Channel != release.Channel ||
		release.OperationID != operationIDForRelease(release.ID) || release.DeploymentID == "" {
		return false
	}
	d := destination.Revision
	return d.Kind == "cloud-provision" || d.Kind == "cloud" && d.DestinationID == release.DeploymentID
}

// cloudPublication joins the saved execution and owner receipt. S2C's
// destination object is a digest of host coordinates, distinct from the
// deployment ID assigned to the server.
type cloudPublication struct {
	step    *CloudStep
	request DeployRequest
	Receipt struct {
		DeploymentID       string    `json:"deployment_id"`
		DestinationID      string    `json:"destination_id"`
		DestinationHost    string    `json:"destination_host"`
		DestinationWorkdir string    `json:"destination_workdir"`
		DestinationDomain  string    `json:"destination_domain"`
		OperationID        string    `json:"operation_id"`
		ScenarioID         string    `json:"scenario_id"`
		TargetKey          string    `json:"target_key"`
		ReleaseDigest      string    `json:"release_digest"`
		BundleSHA256       string    `json:"bundle_sha256"`
		Producer           string    `json:"producer_ref"`
		ExternalReceipt    string    `json:"external_receipt"`
		Outcome            string    `json:"outcome"`
		Health             string    `json:"health"`
		ObservedAt         time.Time `json:"observed_at"`
	} `json:"receipt"`
	Publication *CloudPublication `json:"publication"`
	Evidence    struct {
		Cells         []cloudEvidenceCell `json:"cells"`
		Producer      string              `json:"producer_ref"`
		Passed        bool                `json:"passed"`
		RequiredCells int                 `json:"required_cells"`
		BlockingCells []string            `json:"blocking_cells"`
		TargetKey     string              `json:"target_key"`
		ReleaseDigest string              `json:"release_digest"`
	} `json:"evidence"`
}

type cloudEvidenceCell struct {
	Required    bool   `json:"required"`
	Disposition string `json:"disposition"`
}

func loadCloudPublication(ctx context.Context, repo Repository, release *Release) (*cloudPublication, error) {
	steps, ok := repo.(CloudStepRepository)
	if !ok || release.OperationID != operationIDForRelease(release.ID) || release.DeploymentID == "" {
		return nil, errors.New("cloud publication has no bound operation or deployment")
	}
	op, err := repo.GetOperation(ctx, release.OperationID)
	if err != nil {
		return nil, err
	}
	step, err := steps.GetCloudStep(ctx, release.OperationID)
	if err != nil {
		return nil, err
	}
	return boundCloudPublication(op, step, release)
}

func (op *Operation) belongsToRelease(release *Release) bool {
	return release != nil && op != nil && op.ID == operationIDForRelease(release.ID) &&
		op.ID == release.OperationID && op.ReleaseID == release.ID && op.ProfileID != "" && op.ProfileID == release.ProfileID
}

func (req DeployRequest) matchesReleaseSnapshot(release *Release) bool {
	return req.ReleaseID == release.ID && req.ProfileID == release.ProfileID &&
		req.CandidateID == release.CandidateID && req.DestinationRevisionID == release.DestinationRevisionID &&
		req.ReadinessReviewKey == release.ReadinessReviewKey && req.AuthorizationEpoch == release.AuthorizationEpoch &&
		req.GitCommitHash == release.GitCommitHash && req.ArtifactDigest == release.ArtifactDigest &&
		req.Channel == release.Channel && sameReleasePlatforms(release.Platforms, req.Platforms)
}

// Reconciliation supplies the already-fenced operation and step. Publication
// and recovery must agree on the same release, server and owner evidence.
func boundCloudPublication(op *Operation, step *CloudStep, release *Release) (*cloudPublication, error) {
	if !op.belongsToRelease(release) {
		return nil, errors.New("cloud publication operation is unavailable or mismatched")
	}
	req, err := deployRequestFromSnapshot(op.RequestSnapshot, nil)
	if err != nil || !req.matchesReleaseSnapshot(release) {
		return nil, errors.New("cloud execution snapshot does not match this release")
	}
	if !step.verifiable(op.ID) || step.DeploymentID != release.DeploymentID {
		return nil, errors.New("cloud step does not match this operation and deployment")
	}
	c := &cloudPublication{step: step, request: req}
	if json.Unmarshal(step.Receipt, c) != nil || c.Receipt.DeploymentID == "" {
		return nil, errors.New("saved cloud deployment receipt is unavailable")
	}
	return c, nil
}

// VerifyCloudPublication checks the same saved proof the dossier will read
// before superseding the previous server release.
func VerifyCloudPublication(ctx context.Context, repo Repository, releaseID string) error {
	receipts, ok := repo.(PublicationReceiptRepository)
	if !ok {
		return errors.New("cloud publication receipts are unavailable")
	}
	release, err := repo.Get(ctx, releaseID)
	if err != nil || release == nil {
		return errors.New("cloud release is unavailable")
	}
	cloud, err := loadCloudPublication(ctx, repo, release)
	if err != nil {
		return err
	}
	release.PublicationReceipts, err = receipts.ListPublicationReceipts(ctx, releaseID)
	if err != nil {
		return err
	}
	if alert := cloud.verificationAlert(release); alert != nil {
		return errors.New(alert.Message)
	}
	return nil
}

// The destination identity contract belongs to scenario-to-cloud's
// domain.destinationIdentity. Check its signed coordinates independently of
// the assigned deployment ID and the reviewed DM revision.
func (c *cloudPublication) destinationMatches() bool {
	r := c.Receipt
	if r.ScenarioID == "" || r.DestinationHost == "" || r.DestinationWorkdir == "" || r.DestinationDomain == "" {
		return false
	}
	coordinates := strings.Join([]string{r.ScenarioID, r.DestinationHost, r.DestinationWorkdir, r.DestinationDomain}, "\x00")
	return r.DestinationID == fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(coordinates)))
}

// CloudTargetReceipt is the target's own active-release pointer as the
// cloud owner observed it after activation.
type CloudTargetReceipt struct {
	ActiveRelease   string `json:"active_release"`
	PreviousRelease string `json:"previous_release,omitempty"`
	ActivatedAt     string `json:"activated_at,omitempty"`
	OperationID     string `json:"operation_id,omitempty"`
	Fence           uint64 `json:"fence,omitempty"`
	ReceiptDigest   string `json:"receipt_digest,omitempty"`
}

// CloudPublication is the cloud owner's governed publication record.
type CloudPublication struct {
	Identity                 *CloudPublicationIdentity `json:"identity,omitempty"`
	DeploymentID             string                    `json:"deployment_id,omitempty"`
	ID                       string                    `json:"id"`
	RequestKey               string                    `json:"request_key"`
	ReviewRef                string                    `json:"review_ref,omitempty"`
	ReleaseDigest            string                    `json:"release_digest"`
	State                    string                    `json:"state"`
	OperationID              string                    `json:"operation_id,omitempty"`
	ActivatedReleaseDigest   string                    `json:"activated_release_digest,omitempty"`
	PredecessorReleaseDigest string                    `json:"predecessor_release_digest,omitempty"`
	TargetKey                string                    `json:"target_key"`
	TargetReceipt            *CloudTargetReceipt       `json:"target_receipt,omitempty"`
}

// CloudPublicationIdentity is the owner's review identity. Older local
// envelopes retained only ReviewRef. Never discard an explicit binding.
type CloudPublicationIdentity struct {
	ScenarioID            string   `json:"scenario_id"`
	ProfileID             string   `json:"profile_id"`
	CandidateCommit       string   `json:"candidate_commit"`
	ArtifactDigest        string   `json:"artifact_digest"`
	ReleaseDigest         string   `json:"release_digest"`
	TargetSet             []string `json:"target_set"`
	Channel               string   `json:"channel"`
	CandidateID           string   `json:"candidate_id,omitempty"`
	DestinationRevisionID string   `json:"destination_revision_id,omitempty"`
	AuthorizationEpoch    uint64   `json:"authorization_epoch,omitempty"`
}

func (c *cloudPublication) matchesOwnerPublication(r PublicationReceipt) bool {
	pub := c.Publication
	if pub == nil {
		return r.PredecessorArtifactDigest == ""
	}
	return pub.State == "published" && pub.ReviewRef == r.ReviewKey &&
		pub.PredecessorReleaseDigest == r.PredecessorArtifactDigest && r.ArtifactDigest == c.publicationDigest() &&
		c.matchesActivation(pub) && pub.TargetReceipt.matches(r) && c.matchesOwnerReview(pub.Identity)
}

func (c *cloudPublication) matchesActivation(pub *CloudPublication) bool {
	owner := c.Receipt
	return pub.TargetKey == owner.TargetKey && sameCloudDigest(pub.ReleaseDigest, owner.ReleaseDigest) &&
		(pub.DeploymentID == "" || pub.DeploymentID == owner.DeploymentID) &&
		(pub.OperationID == "" || pub.OperationID == owner.OperationID)
}

func (active *CloudTargetReceipt) matches(r PublicationReceipt) bool {
	return active == nil || sameCloudDigest(active.ActiveRelease, r.ArtifactDigest) &&
		(active.PreviousRelease == "" || active.PreviousRelease == r.PredecessorArtifactDigest)
}

func (c *cloudPublication) matchesOwnerReview(id *CloudPublicationIdentity) bool {
	req, owner := c.request, c.Receipt
	return id == nil || id.ProfileID == req.ProfileID && id.ScenarioID == owner.ScenarioID &&
		id.Channel == req.Channel && id.CandidateCommit == req.GitCommitHash && id.ArtifactDigest == req.ArtifactDigest &&
		sameCloudDigest(id.ReleaseDigest, owner.ReleaseDigest) && slices.Contains(id.TargetSet, owner.TargetKey) &&
		id.matchesReviewBinding(req)
}

func (id *CloudPublicationIdentity) matchesReviewBinding(req DeployRequest) bool {
	// The owner contract permits the release-bound extras as one group.
	if id.CandidateID == "" && id.DestinationRevisionID == "" && id.AuthorizationEpoch == 0 {
		return true
	}
	return id.CandidateID == req.CandidateID && id.DestinationRevisionID == req.DestinationRevisionID && id.AuthorizationEpoch == req.AuthorizationEpoch
}

func (c *cloudPublication) evidencePassed() bool {
	owner, evidence := c.Receipt, c.Evidence
	if !evidence.Passed || evidence.Producer != "scenario-to-cloud" || evidence.RequiredCells < 1 || len(evidence.BlockingCells) > 0 ||
		!sameCloudDigest(evidence.ReleaseDigest, owner.ReleaseDigest) || (evidence.TargetKey != "" && evidence.TargetKey != owner.TargetKey) {
		return false
	}
	return !slices.ContainsFunc(evidence.Cells, func(cell cloudEvidenceCell) bool { return cell.Required && cell.Disposition != "passed" })
}

func (c *cloudPublication) matchesDeployment(release *Release) bool {
	owner, req := c.Receipt, c.request
	return owner.DeploymentID == release.DeploymentID && (req.CloudExistingDeploymentID == "" || req.CloudExistingDeploymentID == owner.DeploymentID) &&
		owner.OperationID != "" && (owner.OperationID == c.step.OwnerOperationID || owner.OperationID == c.step.OperationID) &&
		owner.TargetKey != "" && (req.CloudTargetID == "" || owner.TargetKey == req.CloudTargetID)
}

func (c *cloudPublication) matchesReceipt(r PublicationReceipt) bool {
	owner := c.Receipt
	return owner.ScenarioID != "" && r.TargetID == "cloud:"+owner.ScenarioID && r.DestinationObject == owner.DestinationID &&
		r.ExternalReceipt == owner.ExternalReceipt && r.ObservedAt.Equal(owner.ObservedAt) &&
		owner.Producer == r.Producer && owner.Health == "healthy" && owner.Outcome == "deployed" &&
		sameCloudDigest(r.ArtifactDigest, owner.ReleaseDigest)
}

func (r PublicationReceipt) matchesCloudRelease(release *Release) bool {
	return r.TrustedPublication() && r.Outcome == ReceiptVerified && r.Producer == "scenario-to-cloud" &&
		r.CandidateID == release.CandidateID && r.DestinationRevisionID == release.DestinationRevisionID &&
		r.ReviewKey != "" && r.ReviewKey == release.ReadinessReviewKey
}

func (c *cloudPublication) matches(release *Release, r PublicationReceipt) bool {
	owner, req := c.Receipt, c.request
	return r.matchesCloudRelease(release) && c.matchesDeployment(release) && c.destinationMatches() &&
		c.matchesReceipt(r) && c.evidencePassed() && c.matchesOwnerPublication(r) &&
		sameCloudDigest(req.CloudBundleSHA256, owner.BundleSHA256) &&
		(req.CloudCandidateReleaseDigest == "" || sameCloudDigest(req.CloudCandidateReleaseDigest, owner.ReleaseDigest))
}

func (c *cloudPublication) serviceVerified() bool {
	s := c.step
	var service struct {
		Healthy      bool      `json:"healthy"`
		DeploymentID string    `json:"deployment_id"`
		ObservedAt   time.Time `json:"observed_at"`
		Digest       string    `json:"observed_release_digest"`
	}
	return s.VerificationState == "passed" && s.VerificationKey == CloudVerificationIdempotencyKey(s.OperationID) && s.VerificationRequestDigest != "" &&
		json.Unmarshal(s.VerificationReceipt, &service) == nil && service.Healthy && !service.ObservedAt.IsZero() &&
		service.DeploymentID == s.DeploymentID && sameCloudDigest(service.Digest, c.Receipt.BundleSHA256)
}

func (c *cloudPublication) journeyVerified(release *Release) bool {
	return c.step.TargetVerificationState == "passed" && c.matchesJourney(release, validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED)
}

// CloudReceiptHTTPSOrigin canonicalizes the destination identically when
// admitting the Test Genie journey and checking its durable result.
func CloudReceiptHTTPSOrigin(domain string) (string, error) {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return "", fmt.Errorf("S2C receipt has no destination domain for HTTPS target verification")
	}
	value := domain
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	u, err := url.Parse(value)
	if err != nil || !exactHTTPSOrigin(u) {
		return "", fmt.Errorf("S2C destination domain is not an exact HTTPS origin")
	}
	return "https://" + strings.ToLower(u.Host), nil
}

func exactHTTPSOrigin(u *url.URL) bool {
	return u.Scheme == "https" && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Path == "" || u.Path == "/")
}

func (c *cloudPublication) matchesJourney(release *Release, state validationv1.ReceiptState) bool {
	s := c.step
	var journey CloudJourneyRecord
	var receipt validationv1.ValidationReceipt
	if s.TargetVerificationKey != CloudTargetVerificationIdempotencyKey(s.OperationID) || s.TargetVerificationRequestDigest == "" ||
		!journey.decode(s.TargetVerificationReceipt) || protojson.Unmarshal(journey.Receipt, &receipt) != nil ||
		receipt.GetState() != state || !journey.matches(&receipt) {
		return false
	}
	return c.matchesJourneyTarget(release, journey.Binding) &&
		c.matchesQualification(release, &receipt) && journeyEvidenceComplete(&receipt, c.Receipt.ScenarioID)
}

func (c *cloudPublication) matchesJourneyTarget(release *Release, binding *validationv1.CloudTargetVerification) bool {
	origin, err := CloudReceiptHTTPSOrigin(c.Receipt.DestinationDomain)
	return err == nil && binding.GetHttpsOrigin() == origin && binding.GetDeploymentId() == release.DeploymentID &&
		binding.GetTargetKey() == c.Receipt.TargetKey && sameCloudDigest(binding.GetExpectedS2CReleaseDigest(), c.Receipt.ReleaseDigest) &&
		sameCloudDigest(binding.GetExpectedDeployedBundleSha256(), c.Receipt.BundleSHA256)
}

func (c *cloudPublication) matchesQualification(release *Release, receipt *validationv1.ValidationReceipt) bool {
	return c.matchesJourneyQualification(release, receipt.GetReleaseQualification()) && receipt.GetObservedIdentity().GetCommit() == release.GitCommitHash
}

func (c *cloudPublication) matchesJourneyQualification(release *Release, qualification *validationv1.ReleaseQualificationIdentity) bool {
	return qualification.GetCandidateId() == release.CandidateID && qualification.GetDestinationRevisionId() == release.DestinationRevisionID &&
		qualification.GetProfileId() == release.ProfileID && qualification.GetScenario() == c.Receipt.ScenarioID && qualification.GetChannel() == release.Channel &&
		qualification.GetAuthorizationEpoch() == release.AuthorizationEpoch && qualification.GetArtifactDigest() == release.ArtifactDigest &&
		qualification.GetCandidateCommit() == release.GitCommitHash
}

func journeyEvidenceComplete(receipt *validationv1.ValidationReceipt, scenario string) bool {
	set := receipt.GetProducedEvidenceSet()
	return receipt.GetReceiptId() != "" && set.GetProducerReceiptId() == receipt.GetReceiptId() && set.GetProducer() == "target-journey-verification" &&
		set.GetTarget() == scenario && set.GetRunId() != "" && set.GetCatalogDigest() != "" && set.GetCandidateIdentity() != "" && len(set.GetArtifacts()) > 0
}
