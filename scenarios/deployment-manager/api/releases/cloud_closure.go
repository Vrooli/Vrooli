package releases

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"deployment-manager/shared"
	"github.com/gorilla/mux"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

// CloudPublicationClosure preserves the review and serving build when a
// human closes a release without promoting it. The step retains the exact
// journey outcome independently of the review evidence.
type CloudPublicationClosure struct {
	ReviewKey              string    `json:"review_key"`
	OriginalEvidenceDigest string    `json:"original_evidence_digest"`
	CurrentEvidenceDigest  string    `json:"current_evidence_digest"`
	DeploymentID           string    `json:"deployment_id"`
	ObservedBundleSHA256   string    `json:"observed_bundle_sha256"`
	ObservedHealthy        bool      `json:"observed_healthy"`
	ObservedAt             time.Time `json:"observed_at"`
	ClosedBy               string    `json:"closed_by"`
	ClosedAt               time.Time `json:"closed_at"`
}

func (c *CloudPublicationClosure) Proto() *releasesv1.CloudPublicationClosure {
	if c == nil {
		return nil
	}
	return &releasesv1.CloudPublicationClosure{ReviewKey: c.ReviewKey,
		OriginalEvidenceDigest: c.OriginalEvidenceDigest, CurrentEvidenceDigest: c.CurrentEvidenceDigest,
		DeploymentId: c.DeploymentID, ObservedBundleSha256: c.ObservedBundleSHA256,
		ObservedHealthy: c.ObservedHealthy, ObservedAt: protoTime(c.ObservedAt), ClosedBy: c.ClosedBy, ClosedAt: protoTime(c.ClosedAt)}
}

func closureFromProto(c *releasesv1.CloudPublicationClosure) *CloudPublicationClosure {
	if c == nil {
		return nil
	}
	return &CloudPublicationClosure{ReviewKey: c.ReviewKey,
		OriginalEvidenceDigest: c.OriginalEvidenceDigest, CurrentEvidenceDigest: c.CurrentEvidenceDigest,
		DeploymentID: c.DeploymentId, ObservedBundleSHA256: c.ObservedBundleSha256,
		ObservedHealthy: c.ObservedHealthy, ObservedAt: fromProtoTime(c.ObservedAt), ClosedBy: c.ClosedBy, ClosedAt: fromProtoTime(c.ClosedAt)}
}

const closureReason = "Closed without promotion because the review evidence changed. The server was serving this build at closure. Review recovery or prepare a new release."

type cloudClosureRepository interface {
	CloudStepRepository
	closeUnapprovedCloudRelease(context.Context, *Operation, *Release, *cloudPublication, CloudPublicationClosure) error
}

// CloseUnapprovedCloudRelease is an independent release decision. Neither a
// failed resume nor a health observation can make this decision for the user.
func (h *Handler) CloseUnapprovedCloudRelease(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuthorization(w, r) {
		return
	}
	id := strings.TrimSpace(mux.Vars(r)["operation_id"])
	if h.actor == nil || h.identity == nil || h.closureEvidence == nil {
		shared.JSONError(w, "the release decision authority is unavailable", http.StatusServiceUnavailable)
		return
	}
	actor, err := h.actor(r.Context())
	if err != nil || strings.TrimSpace(actor) == "" {
		shared.JSONError(w, "a verified release decision maker is required", http.StatusForbidden)
		return
	}
	if h.resumableOperation(w, r, id) == nil {
		return
	}
	ctx, fenced, lease := h.claimCloudOperation(w, r, id, operationLeaseDuration, "another worker owns this release")
	if lease == nil {
		return
	}
	defer func() { _ = fenced.ReleaseOperationLease(context.WithoutCancel(ctx), lease) }()
	if err := h.closeCloudRelease(ctx, id, actor); err != nil {
		shared.JSONError(w, err.Error(), http.StatusConflict)
		return
	}
	h.writeOperationStanding(w, r, id)
}

func (h *Handler) closeCloudRelease(ctx context.Context, id, actor string) error {
	store, ok := h.repo.(cloudClosureRepository)
	if !ok {
		return errors.New("cloud closure storage is unavailable")
	}
	op, err := h.repo.GetOperation(ctx, id)
	if err != nil || op == nil || !canCloseRelease(op.Status) || op.retirementRecorded() {
		return errors.New("only a failed or unresolved release can be closed")
	}
	release, err := h.repo.Get(ctx, op.ReleaseID)
	if err != nil || release == nil || !canCloseRelease(release.Status) {
		return errors.New("only a failed or unresolved cloud activation can be closed")
	}
	cloud, err := h.confirmCloudChecks(ctx, store, op, release)
	if err != nil {
		return err
	}
	return h.observeAndClose(ctx, store, op, release, cloud, actor)
}

func (h *Handler) confirmCloudChecks(ctx context.Context, store CloudStepRepository, op *Operation, release *Release) (*cloudPublication, error) {
	step, err := store.GetCloudStep(ctx, op.ID)
	if err != nil {
		return nil, errors.New("the saved cloud step is unavailable")
	}
	return h.confirmRecordedChecks(ctx, op, step, release)
}

// Both a serving closure and an independently retired server must prove
// exactly what happened to the original deployment and customer journey.
func (h *Handler) confirmRecordedChecks(ctx context.Context, op *Operation, step *CloudStep, release *Release) (*cloudPublication, error) {
	cloud, err := boundCloudPublication(op, step, release)
	if err != nil {
		return nil, err
	}
	if !cloud.directFailure(release) {
		if op.Status != OperationAmbiguous || release.Status != StatusAmbiguous {
			return nil, errors.New("this release has no outstanding closure decision")
		}
		if err := h.checkClosureJourney(ctx, cloud, release); err != nil {
			return nil, err
		}
	}
	if err := h.checkRecoveryPublication(ctx, release, cloud); err != nil {
		return nil, err
	}
	return cloud, nil
}

func (h *Handler) observeAndClose(ctx context.Context, store cloudClosureRepository, op *Operation, release *Release, cloud *cloudPublication, actor string) error {
	decision, err := h.cloudClosureReview(ctx, release, cloud.step)
	if err != nil {
		return err
	}
	owner, ok := h.orch.(ReleaseObservationProvider)
	if !ok {
		return errors.New("the cloud health owner is unavailable")
	}
	check, err := owner.ObserveRelease(ctx, release)
	if err != nil || !cloud.confirmedBundle(check) {
		return errors.New("the owner could not confirm this deployment and bundle. Check current service health before closing")
	}
	if latest, err := h.cloudClosureReview(ctx, release, cloud.step); err != nil || latest != decision {
		return errors.New("the review changed while checking the server. Refresh the operation before deciding")
	}
	decision.ObservedBundleSHA256 = check.ObservedReleaseDigest
	// A failed health check on this exact serving bundle still needs the
	// human recovery handoff. Neither result can authorize promotion.
	decision.ObservedHealthy = check.Healthy
	decision.ObservedAt = check.ObservedAt.UTC()
	decision.ClosedAt = time.Now().UTC()
	decision.ClosedBy = actor
	if err := store.closeUnapprovedCloudRelease(ctx, op, release, cloud, decision); err != nil {
		return errors.New("the decision could not be saved under this lease. Refresh the operation before trying again")
	}
	return nil
}

func (cloud *cloudPublication) confirmedBundle(check *OwnerObservation) bool {
	return check != nil && !check.ObservedAt.IsZero() && check.DeploymentID == cloud.Receipt.DeploymentID &&
		verifiedCloudDigest(check.ExpectedReleaseDigest, cloud.Receipt.BundleSHA256) &&
		verifiedCloudDigest(check.ObservedReleaseDigest, cloud.Receipt.BundleSHA256)
}

func (h *Handler) originalCloudReview(ctx context.Context, release *Release) (*ReviewRecord, error) {
	body := release.reviewRequest()
	saved, err := h.identity.GetReview(ctx, body.ReadinessReviewKey)
	if err != nil || saved == nil || saved.ID != body.ReadinessReviewKey || saved.ApprovedAt == nil || saved.Binding.EvidenceSetDigest == "" {
		return nil, errors.New("the original approval binding is unavailable")
	}
	if err := saved.Binding.coversStart(body, body.Channel, body.Platforms, release.CandidateID, release.DestinationRevisionID); err != nil {
		return nil, err
	}
	return saved, nil
}

func (h *Handler) cloudClosureReview(ctx context.Context, release *Release, step *CloudStep) (CloudPublicationClosure, error) {
	var decision CloudPublicationClosure
	saved, err := h.originalCloudReview(ctx, release)
	if err != nil {
		return decision, err
	}
	body := release.reviewRequest()
	current, err := h.closureEvidence(ctx, body.ReadinessReviewKey)
	if err != nil || current == nil || !current.matchesRelease(release.ProfileID, body) || !current.matchesBinding(body) {
		return decision, errors.New("refresh readiness evidence for this exact release before closing")
	}
	original, fresh := saved.Binding.EvidenceSetDigest, current.EvidenceSetDigest
	if fresh == "" || (step.State != "recovery_decision_required" && !step.JourneyNeedsDecision() && !changedEvidence(original, fresh)) {
		return decision, errors.New("the review evidence has not changed. Use Resume verification for the original approval")
	}
	return CloudPublicationClosure{ReviewKey: body.ReadinessReviewKey, DeploymentID: release.DeploymentID,
		OriginalEvidenceDigest: original, CurrentEvidenceDigest: fresh}, nil
}

func changedEvidence(original, current string) bool {
	return original != "" && current != "" && original != current
}

func (cloud *cloudPublication) closedWithoutPromotion(release *Release) bool {
	c := cloud.step.PublicationClosure
	return cloud.closureMatches(release) && changedEvidence(c.OriginalEvidenceDigest, c.CurrentEvidenceDigest) && cloud.journeyVerified(release)
}

func (cloud *cloudPublication) closureMatches(release *Release) bool {
	return cloud.closedOnServingBundle(release) && cloud.serviceVerified()
}

func (cloud *cloudPublication) closedOnServingBundle(release *Release) bool {
	c := cloud.step.PublicationClosure
	return c != nil && c.OriginalEvidenceDigest != "" && c.CurrentEvidenceDigest != "" &&
		c.ReviewKey == release.ReadinessReviewKey && c.DeploymentID == release.DeploymentID &&
		verifiedCloudDigest(c.ObservedBundleSHA256, cloud.Receipt.BundleSHA256) &&
		c.ClosedBy != "" && !c.ObservedAt.IsZero() && !c.ClosedAt.IsZero()
}

// WithClosureEvidenceLookup reads retained facts only. It cannot grant
// permission to publish or resume an interrupted verification.
func (h *Handler) WithClosureEvidenceLookup(lookup func(context.Context, string) (*ReadinessApproval, error)) *Handler {
	h.closureEvidence = lookup
	return h
}
