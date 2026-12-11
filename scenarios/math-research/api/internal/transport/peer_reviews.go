package transport

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	"google.golang.org/protobuf/types/known/timestamppb"

	"math-research/internal/research"
)

func (h Handler) RecordPeerReview(ctx context.Context, req *connect.Request[researchv1.RecordPeerReviewRequest]) (*connect.Response[researchv1.RecordPeerReviewResponse], error) {
	input := req.Msg.GetInput()
	findings := make([]research.PeerReviewFinding, 0, len(input.GetFindings()))
	for _, finding := range input.GetFindings() {
		findings = append(findings, research.PeerReviewFinding{
			Kind:            research.PeerReviewFindingKind(claimEnumName("PEER_REVIEW_FINDING_KIND_", finding.GetKind().String())),
			Description:     finding.GetDescription(),
			Resolution:      research.PeerReviewFindingResolution(claimEnumName("PEER_REVIEW_FINDING_RESOLUTION_", finding.GetResolution().String())),
			ResolutionNotes: finding.GetResolutionNotes(),
		})
	}
	review, err := h.Service.RecordPeerReview(ctx, research.PeerReviewInput{
		PeerReviewRevision: research.PeerReviewRevision{
			ClaimID: input.GetClaimId(), TargetSHA256: input.GetTargetSha256(), DraftSHA256: input.GetDraftSha256(),
		},
		Author: input.GetAuthor(), Reviewer: input.GetReviewer(),
		EvidenceKind:   research.PeerReviewEvidenceKind(claimEnumName("PEER_REVIEW_EVIDENCE_KIND_", input.GetEvidenceKind().String())),
		ReviewedScope:  input.GetReviewedScope(),
		CoverageLimits: input.GetCoverageLimits(),
		Verdict:        research.PeerReviewVerdict(claimEnumName("PEER_REVIEW_VERDICT_", input.GetVerdict().String())),
		Findings:       findings, SupersedesReviewID: input.GetSupersedesReviewId(), ReplayID: input.GetReplayId(),
	})
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.RecordPeerReviewResponse{Review: peerReviewProto(review)}), nil
}

func (h Handler) GetPeerReviews(ctx context.Context, req *connect.Request[researchv1.GetPeerReviewsRequest]) (*connect.Response[researchv1.GetPeerReviewsResponse], error) {
	page, err := h.Service.GetPeerReviews(ctx, research.PeerReviewRevision{
		ClaimID: req.Msg.GetClaimId(), TargetSHA256: req.Msg.GetTargetSha256(), DraftSHA256: req.Msg.GetDraftSha256(),
	}, req.Msg.GetAfterReviewId())
	if err != nil {
		return nil, connectError(err)
	}
	response := &researchv1.GetPeerReviewsResponse{Claim: claimProto(page.Claim), NextAfterReviewId: page.NextAfterReviewID}
	for _, review := range page.Reviews {
		response.Reviews = append(response.Reviews, peerReviewProto(review))
	}
	for _, disposition := range page.Dispositions {
		response.Dispositions = append(response.Dispositions, &researchv1.PeerReviewDisposition{
			EvidenceKind: peerReviewKindProto(disposition.EvidenceKind), Verdict: peerReviewVerdictProto(disposition.Verdict),
		})
	}
	return connect.NewResponse(response), nil
}

func peerReviewProto(review research.PeerReview) *researchv1.PeerReview {
	input := review.Input
	findings := make([]*researchv1.PeerReviewFinding, 0, len(input.Findings))
	for _, finding := range input.Findings {
		findings = append(findings, &researchv1.PeerReviewFinding{
			Kind:            researchv1.PeerReviewFindingKind(researchv1.PeerReviewFindingKind_value["PEER_REVIEW_FINDING_KIND_"+strings.ToUpper(string(finding.Kind))]),
			Description:     finding.Description,
			Resolution:      researchv1.PeerReviewFindingResolution(researchv1.PeerReviewFindingResolution_value["PEER_REVIEW_FINDING_RESOLUTION_"+strings.ToUpper(string(finding.Resolution))]),
			ResolutionNotes: finding.ResolutionNotes,
		})
	}
	return &researchv1.PeerReview{
		ReviewId: review.ID, RecordedAt: timestamppb.New(review.RecordedAt), Current: review.Current,
		Input: &researchv1.PeerReviewInput{
			ClaimId: input.ClaimID, TargetSha256: input.TargetSHA256, DraftSha256: input.DraftSHA256,
			Author: input.Author, Reviewer: input.Reviewer, EvidenceKind: peerReviewKindProto(input.EvidenceKind),
			ReviewedScope: input.ReviewedScope, CoverageLimits: input.CoverageLimits, Verdict: peerReviewVerdictProto(input.Verdict),
			Findings: findings, SupersedesReviewId: input.SupersedesReviewID, ReplayId: input.ReplayID,
		},
	}
}

func peerReviewKindProto(kind research.PeerReviewEvidenceKind) researchv1.PeerReviewEvidenceKind {
	return researchv1.PeerReviewEvidenceKind(researchv1.PeerReviewEvidenceKind_value["PEER_REVIEW_EVIDENCE_KIND_"+strings.ToUpper(string(kind))])
}

func peerReviewVerdictProto(verdict research.PeerReviewVerdict) researchv1.PeerReviewVerdict {
	return researchv1.PeerReviewVerdict(researchv1.PeerReviewVerdict_value["PEER_REVIEW_VERDICT_"+strings.ToUpper(string(verdict))])
}
