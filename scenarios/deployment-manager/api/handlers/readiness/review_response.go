package readinesshandler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"time"

	"deployment-manager/readiness"

	"connectrpc.com/connect"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (h *ConnectHandler) response(ctx context.Context, key string) (*connect.Response[readinessv1.ReviewResponse], error) {
	review, err := h.repo.Get(ctx, key)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && review == nil) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("This review is unavailable. Return to all reviews to choose another."))
	}
	if err != nil {
		return nil, internal(err)
	}
	evidence, findings, err := h.repo.ListEvaluation(ctx, key)
	if err != nil {
		return nil, internal(err)
	}
	result := toResponse(review, evidence, findings, nextActions(h.policy, findings), false)
	if review.Identity.PolicyVersion == h.policy.Version {
		checks, err := h.approvalChecks(ctx, *review, evidence)
		if err != nil {
			return nil, internal(err)
		}
		describeCurrentReview(result, h.policy, *review, evidence, checks)
	}
	return connect.NewResponse(result), nil
}

// A saved observation and its current disposition are separate facts.
// Keep the observed bytes intact for clients comparing evidence.
func describeCurrentReview(result *readinessv1.ReviewResponse, policy readiness.Checklist, review readiness.Review, evidence []readiness.EvidenceItem, checks readiness.ApprovalChecks) {
	result.Facts = readiness.EvaluatedFacts(policy, evidence)
	canApprove := review.Status == readiness.ReviewAgentReview || review.Status == readiness.ReviewApproved
	result.ApprovalReady = canApprove && checks.Validate(policy, review, evidence) == nil
	if canApprove && checks.CoverageIssue != nil {
		result.NextActions = append(result.NextActions, checks.CoverageIssue.Error())
	}
	if canApprove && checks.ComparisonIssue != nil {
		result.NextActions = append(result.NextActions, checks.ComparisonIssue.Error())
	}
	items := policy.ByID()
	for i, item := range evidence {
		criterion, ok := items[item.CriterionID]
		if !ok {
			continue
		}
		view := result.Evidence[i].Fields
		view["title"] = structpb.NewStringValue(criterion.Title)
		view["owner"] = structpb.NewStringValue(criterion.Owner)
		view["repair_skill"] = structpb.NewStringValue(criterion.Remediation.Skill)
		view["repair_topic"] = structpb.NewStringValue(criterion.Remediation.Topic)
		view["expectation"] = structpb.NewStringValue(criterion.Acceptance.Then)
		if expiry, ok := checks.EvidenceExpiry(criterion, item); ok {
			view["expires_at"] = structpb.NewStringValue(expiry.UTC().Format(time.RFC3339Nano))
		}
		if criterion.HumanReview != nil {
			view["independent_review"] = structpb.NewStringValue(criterion.HumanReview.Kind)
			if check, ok := checks.Human[criterion.ID]; ok {
				view["reviewer"] = structpb.NewStringValue(check.Actor)
				view["human_verdict"] = structpb.NewStringValue(check.Verdict)
				view["human_reference"] = structpb.NewStringValue(check.EvidenceReference)
				view["reviewed_at"] = structpb.NewStringValue(check.ReviewedAt.UTC().Format(time.RFC3339Nano))
			}
		}
		if waiver, ok := checks.Waivers[criterion.ID]; ok && item.Status == readiness.SignalWaived {
			view["waiver_until"] = structpb.NewStringValue(waiver.ExpiresAt.UTC().Format(time.RFC3339Nano))
			view["waiver_reason"] = structpb.NewStringValue(waiver.Reason)
		}
	}
}

func toDomainIdentity(value *readinessv1.ReviewIdentity) readiness.ReviewIdentity {
	return readiness.ReviewIdentity{Scenario: value.Scenario, ProfileID: value.ProfileId, CandidateCommit: value.CandidateCommit, ArtifactDigest: value.ArtifactDigest, Targets: value.Targets, Channel: value.Channel, PolicyVersion: int(value.PolicyVersion), CandidateID: value.CandidateId, DestinationRevisionID: value.DestinationRevisionId, AuthorizationEpoch: value.AuthorizationEpoch}
}

func toProtoIdentity(value readiness.ReviewIdentity) *readinessv1.ReviewIdentity {
	if value.PolicyVersion < 0 || value.PolicyVersion > math.MaxInt32 {
		return nil
	}
	return &readinessv1.ReviewIdentity{Scenario: value.Scenario, ProfileId: value.ProfileID, CandidateCommit: value.CandidateCommit, ArtifactDigest: value.ArtifactDigest, Targets: value.Targets, Channel: value.Channel, PolicyVersion: int32(value.PolicyVersion), CandidateId: value.CandidateID, DestinationRevisionId: value.DestinationRevisionID, AuthorizationEpoch: value.AuthorizationEpoch}
}

func toResponse(review *readiness.Review, evidence []readiness.EvidenceItem, findings []readiness.ReviewFinding, next []string, deduped bool) *readinessv1.ReviewResponse {
	result := &readinessv1.ReviewResponse{ReviewKey: review.Key, Status: string(review.Status), Identity: toProtoIdentity(review.Identity), ComparisonMode: string(review.ComparisonMode), PredecessorReleaseId: review.PredecessorReleaseID, PredecessorCommit: review.PredecessorCommit, PredecessorArtifactDigest: review.PredecessorArtifactDigest, GoalRef: review.GoalRef, ApprovedBy: review.ApprovedBy, NextActions: next, Deduped: deduped}
	if !review.CreatedAt.IsZero() {
		result.CreatedAt = timestamppb.New(review.CreatedAt)
	}
	if !review.UpdatedAt.IsZero() {
		result.UpdatedAt = timestamppb.New(review.UpdatedAt)
	}
	if review.GoalClosedAt != nil {
		result.GoalClosedAt = timestamppb.New(*review.GoalClosedAt)
	}
	if review.ApprovedAt != nil {
		result.ApprovedAt = timestamppb.New(*review.ApprovedAt)
	}
	for _, value := range findings {
		result.Findings = append(result.Findings, asStruct(value))
	}
	for _, value := range evidence {
		result.Evidence = append(result.Evidence, asStruct(value))
	}
	return result
}

func asStruct(value any) *structpb.Struct {
	data, _ := json.Marshal(value)
	var mapped map[string]any
	_ = json.Unmarshal(data, &mapped)
	result, _ := structpb.NewStruct(mapped)
	return result
}

func policyItem(policy readiness.Checklist, id string) (readiness.Item, bool) {
	for _, item := range policy.Items {
		if item.ID == id {
			return item, true
		}
	}
	return readiness.Item{}, false
}

func nextActions(policy readiness.Checklist, findings []readiness.ReviewFinding) []string {
	if len(findings) == 0 {
		return nil
	}
	actions := make([]string, 0, len(findings))
	for _, finding := range findings {
		criterion, ok := policyItem(policy, finding.CriterionID)
		if !ok {
			continue
		}
		actions = append(actions, readiness.ActionForFinding(criterion, finding.CriterionID, finding.Message))
	}
	sort.Strings(actions)
	return actions
}
