package readinesshandler

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
	"time"

	"deployment-manager/internal/authz"
	"deployment-manager/readiness"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness"
	readinessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness/readinessv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type goalReader interface {
	GoalClosed(context.Context, string) (bool, error)
}

type ConnectHandler struct {
	readinessconnect.UnimplementedReadinessServiceHandler
	preparer                 *readiness.Preparer
	repo                     readiness.ReviewRepository
	goals                    goalReader
	policy                   readiness.Checklist
	now                      func() time.Time
	evidenceAuthorize        func(context.Context) error
	evidenceBindingAuthorize func(context.Context, string) error
}

func NewConnectHandler(preparer *readiness.Preparer, repo readiness.ReviewRepository, goals goalReader) *ConnectHandler {
	return &ConnectHandler{preparer: preparer, repo: repo, goals: goals, policy: readiness.DefaultChecklist(), now: time.Now}
}

func (h *ConnectHandler) GetReviewScope(ctx context.Context, req *connect.Request[readinessv1.GetReviewScopeRequest]) (*connect.Response[readinessv1.GetReviewScopeResponse], error) {
	if err := requireRead(ctx); err != nil {
		return nil, err
	}
	if req == nil || req.Msg.GetIdentity() == nil {
		return nil, invalid(errors.New("candidate identity is required"))
	}
	id, key, err := toDomainIdentity(req.Msg.Identity).CanonicalWithKey()
	if err != nil {
		return nil, invalid(err)
	}
	if id.PolicyVersion != h.policy.Version || h.preparer == nil {
		return nil, failed(errors.New("release policy is unavailable or has changed. Refresh this candidate"))
	}
	facts, err := h.preparer.ReleaseFacts(ctx, id)
	if err != nil {
		return nil, failed(err)
	}
	previous, err := h.previousDeclarations(ctx, key, facts)
	if err != nil {
		return nil, internal(err)
	}
	return connect.NewResponse(&readinessv1.GetReviewScopeResponse{Facts: facts, Declarations: previous}), nil
}

func (h *ConnectHandler) previousDeclarations(ctx context.Context, key string, facts map[string]string) (map[string]string, error) {
	evidence, _, err := h.repo.ListEvaluation(ctx, key)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	previous := readiness.EvaluatedFacts(h.policy, evidence)
	for k := range facts {
		delete(previous, k)
	}
	return previous, nil
}

func (h *ConnectHandler) PrepareReview(ctx context.Context, req *connect.Request[readinessv1.PrepareReviewRequest]) (*connect.Response[readinessv1.ReviewResponse], error) {
	actor, err := requireVerifiedReviewer(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalid(errors.New("request is required"))
	}
	decision, err := h.preparer.Prepare(ctx, readiness.PrepareRequest{
		Identity: readiness.ReviewIdentity{Scenario: req.Msg.Scenario, ProfileID: req.Msg.ProfileId, CandidateCommit: req.Msg.CandidateCommit, ArtifactDigest: req.Msg.ArtifactDigest, Targets: req.Msg.Targets, Channel: req.Msg.Channel, PolicyVersion: int(req.Msg.PolicyVersion), CandidateID: req.Msg.CandidateId, DestinationRevisionID: req.Msg.DestinationRevisionId, AuthorizationEpoch: req.Msg.AuthorizationEpoch},
		Facts:    req.Msg.Facts, DeclaredBy: actor, Deliverable: req.Msg.Deliverable, Trigger: req.Msg.Trigger,
		ExistingCloudUpdatePreview: existingCloudUpdatePreviewFromProto(req.Msg.ExistingCloudUpdatePreview),
	})
	if err != nil {
		return nil, failed(err)
	}
	result, err := h.response(ctx, decision.Review.Key)
	if err != nil {
		return nil, err
	}
	result.Msg.NextActions, result.Msg.Deduped = decision.Next, decision.Deduped
	return result, nil
}

func existingCloudUpdatePreviewFromProto(value *readinessv1.ExistingCloudUpdatePreviewInput) *readiness.ExistingCloudUpdatePreviewInput {
	if value == nil {
		return nil
	}
	return &readiness.ExistingCloudUpdatePreviewInput{
		DeploymentID: value.GetDeploymentId(), TargetID: value.GetTargetId(), ManifestJSON: value.GetManifestJson(),
		CandidateReleaseDigest: value.GetCandidateReleaseDigest(),
		CandidateBundleSHA256:  value.GetCandidateBundleSha256(), CandidateBundleSizeBytes: value.GetCandidateBundleSizeBytes(),
		CandidateBundlePath: value.GetCandidateBundlePath(), DataCompatibility: value.GetDataCompatibility(),
	}
}

func (h *ConnectHandler) GetReview(ctx context.Context, req *connect.Request[readinessv1.GetReviewRequest]) (*connect.Response[readinessv1.ReviewResponse], error) {
	if err := requireRead(ctx); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil || req.Msg.ReviewKey == "" {
		return nil, invalid(errors.New("review_key is required"))
	}
	return h.response(ctx, req.Msg.ReviewKey)
}

func (h *ConnectHandler) ListReviews(ctx context.Context, req *connect.Request[readinessv1.ListReviewsRequest]) (*connect.Response[readinessv1.ListReviewsResponse], error) {
	if err := requireRead(ctx); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalid(errors.New("request is required"))
	}
	query, err := reviewQuery(req.Msg)
	if err != nil {
		return nil, invalid(err)
	}
	size := query.Limit - 1
	reviews, err := h.repo.ListReviews(ctx, query)
	if err != nil {
		return nil, internal(err)
	}
	result := &readinessv1.ListReviewsResponse{}
	if len(reviews) > size {
		result.NextPageToken = reviews[size-1].Key
		reviews = reviews[:size]
	}
	result.Count = int32(len(reviews))
	for index := range reviews {
		if req.Msg.SummaryOnly {
			result.Reviews = append(result.Reviews, toResponse(&reviews[index], nil, nil, nil, false))
			continue
		}
		evidence, findings, err := h.repo.ListEvaluation(ctx, reviews[index].Key)
		if err != nil {
			return nil, internal(err)
		}
		result.Reviews = append(result.Reviews, toResponse(&reviews[index], evidence, findings, nextActions(h.policy, findings), false))
	}
	return connect.NewResponse(result), nil
}

func reviewQuery(msg *readinessv1.ListReviewsRequest) (readiness.ReviewQuery, error) {
	size := int(msg.PageSize)
	status := readiness.ReviewStatus(msg.Status)
	if size < 0 || size > 500 || (status != "" && !readiness.ValidReviewStatus(status)) {
		return readiness.ReviewQuery{}, errors.New("unknown review status or page size outside 0–500")
	}
	if size == 0 {
		size = 100
	}
	return readiness.ReviewQuery{
		Scenario: msg.Scenario, ProfileID: msg.ProfileId, Status: status,
		After: msg.PageToken, Limit: size + 1,
	}, nil
}

func (h *ConnectHandler) ListReviewWaivers(ctx context.Context, req *connect.Request[readinessv1.ListReviewWaiversRequest]) (*connect.Response[readinessv1.ListReviewWaiversResponse], error) {
	if err := requireRead(ctx); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalid(errors.New("request is required"))
	}
	waivers, err := h.repo.ListWaivers(ctx, req.Msg.ReviewKey, int(req.Msg.PageSize))
	if err != nil {
		return nil, internal(err)
	}
	if len(waivers) > math.MaxInt32 {
		return nil, internal(errors.New("too many waivers"))
	}
	result := &readinessv1.ListReviewWaiversResponse{Count: int32(len(waivers))}
	for _, waiver := range waivers {
		result.Waivers = append(result.Waivers, &readinessv1.ReviewWaiver{ReviewKey: waiver.ReviewKey, CriterionId: waiver.CriterionID, Actor: waiver.Actor, Reason: waiver.Reason, ExpiresAt: timestamppb.New(waiver.ExpiresAt), InvalidationTrigger: waiver.Trigger, CreatedAt: timestamppb.New(waiver.CreatedAt)})
	}
	return connect.NewResponse(result), nil
}

func (h *ConnectHandler) SynchronizeGoalClosure(ctx context.Context, req *connect.Request[readinessv1.SynchronizeGoalClosureRequest]) (*connect.Response[readinessv1.ReviewResponse], error) {
	if _, err := requireVerifiedReviewer(ctx); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil || req.Msg.ReviewKey == "" {
		return nil, invalid(errors.New("review_key is required"))
	}
	review, err := h.repo.Get(ctx, req.Msg.ReviewKey)
	if err != nil {
		return nil, internal(err)
	}

	if err := h.confirmGoal(ctx, review); err != nil {
		return nil, err
	}
	if review.GoalClosedAt == nil {
		if err := h.repo.RecordGoalClosure(ctx, review.Key, h.now().UTC()); err != nil {
			return nil, internal(err)
		}
	}
	return h.response(ctx, review.Key)
}

func (h *ConnectHandler) confirmGoal(ctx context.Context, review *readiness.Review) error {
	if review == nil || review.GoalRef == "" || h.goals == nil {
		return failed(errors.New("review has no configured independent goal"))
	}
	closed, err := h.goals.GoalClosed(ctx, review.GoalRef)
	if err != nil {
		return unavailable(err)
	}
	if !closed {
		return failed(errors.New("independent readiness goal is not closed"))
	}

	return nil
}

func (h *ConnectHandler) ApproveReview(ctx context.Context, req *connect.Request[readinessv1.ApproveReviewRequest]) (*connect.Response[readinessv1.ReviewResponse], error) {
	actor, authErr := requireVerifiedReviewer(ctx)
	if authErr != nil {
		return nil, authErr
	}
	if req == nil || req.Msg == nil || req.Msg.Identity == nil || req.Msg.ReviewKey == "" {
		return nil, invalid(errors.New("review_key and identity are required"))
	}
	if err := h.approveReviewCore(ctx, req.Msg.ReviewKey, toDomainIdentity(req.Msg.Identity), actor); err != nil {
		return nil, err
	}
	return h.response(ctx, req.Msg.ReviewKey)
}

// approveReviewCore is the artifact-bound re-validation + approval path shared by
// the synchronous ApproveReview RPC and the ask-don't-block resolution webhook.
// It re-reads the stored review, refuses unless the supplied identity canonically
// hashes to exactly that review (so a replay or artifact mismatch cannot ship a
// different artifact), re-runs the current-evidence + goal-closure validation,
// and only then records the approval under approvedBy — the VERIFIED HUMAN
// subject, never the requesting agent. Returned errors are already connect-coded.
func (h *ConnectHandler) approveReviewCore(ctx context.Context, reviewKey string, requestIdentity readiness.ReviewIdentity, approvedBy string) error {
	review, err := h.repo.Get(ctx, reviewKey)
	if err != nil {
		return internal(err)
	}
	if review == nil {
		return failed(errors.New("readiness review was not found"))
	}
	canonical, canonicalKey, err := requestIdentity.CanonicalWithKey()
	if err != nil || canonicalKey != review.Key {
		return failed(errors.New("approval identity does not exactly match the stored review"))
	}
	if err := h.revalidate(ctx, review); err != nil {
		return failed(err)
	}
	if err := h.repo.Approve(ctx, review.Key, canonical, approvedBy, h.now().UTC()); err != nil {
		return failed(err)
	}
	return nil
}

func (h *ConnectHandler) CreateWaiver(ctx context.Context, req *connect.Request[readinessv1.CreateWaiverRequest]) (*connect.Response[readinessv1.ReviewResponse], error) {
	actor, authErr := requireVerifiedReviewer(ctx)
	if authErr != nil {
		return nil, authErr
	}

	if !validWaiver(req) {
		return nil, invalid(errors.New("review, criterion, reason, and valid expiry are required"))
	}
	criterion, ok := policyItem(h.policy, req.Msg.CriterionId)
	if !ok || !criterion.Waiver.Eligible {
		return nil, failed(errors.New("criterion is not waiver eligible"))
	}
	now := h.now().UTC()
	expires := req.Msg.ExpiresAt.AsTime().UTC()
	if !expires.After(now) {
		return nil, failed(errors.New("waiver expiry must be in the future"))
	}
	if criterion.Waiver.MaxAgeSeconds > 0 && expires.After(now.Add(time.Duration(criterion.Waiver.MaxAgeSeconds)*time.Second)) {
		return nil, failed(errors.New("waiver expiry exceeds the criterion policy maximum"))
	}
	if err := h.repo.SaveWaiver(ctx, readiness.ReviewWaiver{ReviewKey: req.Msg.ReviewKey, CriterionID: req.Msg.CriterionId, Actor: actor, Reason: req.Msg.Reason, ExpiresAt: expires, Trigger: req.Msg.InvalidationTrigger, CreatedAt: now}); err != nil {
		return nil, failed(err)
	}
	return h.response(ctx, req.Msg.ReviewKey)
}

func (h *ConnectHandler) RecordHumanCheck(ctx context.Context, req *connect.Request[readinessv1.RecordHumanCheckRequest]) (*connect.Response[readinessv1.ReviewResponse], error) {
	actor, authErr := requireVerifiedReviewer(ctx)
	if authErr != nil {
		return nil, authErr
	}

	if !validHumanCheck(req) {
		return nil, invalid(errors.New("review, human criterion, verdict, evidence reference, and review time are required"))
	}
	verdict := strings.TrimSpace(req.Msg.Verdict)
	if verdict != "passed" && verdict != "failed" {
		return nil, invalid(errors.New("human verdict must be passed or failed"))
	}
	criterion, ok := policyItem(h.policy, req.Msg.CriterionId)
	if !ok || criterion.HumanReview == nil {
		return nil, failed(errors.New("criterion is not an independent human review criterion"))
	}
	if req.Msg.ReviewedAt.AsTime().After(h.now().Add(time.Minute)) {
		return nil, invalid(errors.New("the review time cannot be in the future"))
	}
	if err := h.repo.SaveHumanCheck(ctx, readiness.HumanCheck{ReviewKey: req.Msg.ReviewKey, CriterionID: req.Msg.CriterionId, Verdict: verdict, Actor: actor, EvidenceReference: strings.TrimSpace(req.Msg.EvidenceReference), ReviewedAt: req.Msg.ReviewedAt.AsTime().UTC()}); err != nil {
		return nil, failed(err)
	}
	return h.response(ctx, req.Msg.ReviewKey)
}

func validWaiver(req *connect.Request[readinessv1.CreateWaiverRequest]) bool {
	return req != nil &&
		req.Msg != nil &&
		req.Msg.ExpiresAt != nil &&
		req.Msg.ExpiresAt.IsValid() &&
		strings.TrimSpace(req.Msg.ReviewKey) != "" &&
		strings.TrimSpace(req.Msg.CriterionId) != "" &&
		strings.TrimSpace(req.Msg.Reason) != ""
}

func validHumanCheck(req *connect.Request[readinessv1.RecordHumanCheckRequest]) bool {
	return req != nil &&
		req.Msg != nil &&
		req.Msg.ReviewedAt != nil &&
		req.Msg.ReviewedAt.IsValid() &&
		strings.TrimSpace(req.Msg.ReviewKey) != "" &&
		strings.TrimSpace(req.Msg.CriterionId) != "" &&
		strings.TrimSpace(req.Msg.Verdict) != "" &&
		strings.TrimSpace(req.Msg.EvidenceReference) != ""
}

func requireVerifiedReviewer(ctx context.Context) (string, error) {
	if err := authz.RequireWrite(ctx); err != nil {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("verified human reviewer with deployment-manager write capability is required"))
	}
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsHuman() {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("verified human reviewer identity is required"))
	}
	return principal.Subject, nil
}

func requireRead(ctx context.Context) error {
	if err := authz.RequireRead(ctx); err != nil {
		return connect.NewError(connect.CodePermissionDenied, errors.New("verified deployment-manager read access is required"))
	}
	return nil
}

func (h *ConnectHandler) CheckPolicyProjection(ctx context.Context, req *connect.Request[readinessv1.CheckPolicyProjectionRequest]) (*connect.Response[readinessv1.CheckPolicyProjectionResponse], error) {
	if err := requireRead(ctx); err != nil {
		return nil, err
	}
	candidate := readiness.BuiltInPolicyJSON()
	if req != nil && req.Msg != nil && len(req.Msg.PolicyJson) > 0 {
		candidate = req.Msg.PolicyJson
	}
	if err := readiness.CheckProjection(candidate); err != nil {
		return nil, failed(err)
	}
	if h.policy.Version < 0 || h.policy.Version > math.MaxInt32 || len(h.policy.Items) > math.MaxInt32 {
		return nil, failed(errors.New("policy projection exceeds supported limits"))
	}
	return connect.NewResponse(&readinessv1.CheckPolicyProjectionResponse{PolicyVersion: int32(h.policy.Version), CriterionCount: int32(len(h.policy.Items)), Matches: true}), nil
}

func (h *ConnectHandler) approvalChecks(ctx context.Context, review readiness.Review, evidence []readiness.EvidenceItem) (readiness.ApprovalChecks, error) {
	var resolver readiness.PredecessorResolver
	var coverage map[string]readiness.EvidenceProducer
	if h.preparer != nil {
		resolver = h.preparer.Predecessor
		coverage = h.preparer.Producers
	}
	return readiness.LoadApprovalChecks(ctx, h.repo, review, evidence, resolver, h.now().UTC(), h.policy, coverage)
}

func (h *ConnectHandler) revalidate(ctx context.Context, review *readiness.Review) error {
	evidence, _, err := h.repo.ListEvaluation(ctx, review.Key)
	if err != nil {
		return err
	}
	checks, err := h.approvalChecks(ctx, *review, evidence)
	if err != nil {
		return err
	}
	return checks.Validate(h.policy, *review, evidence)
}

func invalid(err error) error { return connect.NewError(connect.CodeInvalidArgument, err) }

func failed(err error) error { return connect.NewError(connect.CodeFailedPrecondition, err) }

func unavailable(err error) error { return connect.NewError(connect.CodeUnavailable, err) }

func internal(err error) error { return connect.NewError(connect.CodeInternal, err) }
