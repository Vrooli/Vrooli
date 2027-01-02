package main

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	researchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research/research_v1connect"
)

func recordPeerReview(ctx cliapp.OperationContext) (*researchv1.PeerReview, error) {
	var input researchv1.PeerReviewInput
	if err := readClaimInput(ctx.Flag("input"), &input); err != nil {
		return nil, err
	}
	response, err := call(ctx, researchconnect.MathResearchServiceClient.RecordPeerReview, &researchv1.RecordPeerReviewRequest{Input: &input})
	return response.GetReview(), err
}

func getPeerReviews(ctx cliapp.OperationContext) (*researchv1.GetPeerReviewsResponse, error) {
	return call(ctx, researchconnect.MathResearchServiceClient.GetPeerReviews, &researchv1.GetPeerReviewsRequest{
		ClaimId: ctx.Positional("claim-id"), TargetSha256: ctx.Flag("target-sha256"), DraftSha256: ctx.Flag("draft-sha256"),
		AfterReviewId: ctx.Flag("after"),
	})
}

func renderRecordedPeerReview(_ cliapp.OperationContext, review *researchv1.PeerReview) cliapp.MutationReport {
	input := review.GetInput()
	return cliapp.MutationReport{Result: []string{review.GetReviewId(), input.GetClaimId(), peerReviewDisplayVerdict(input.GetVerdict())}}
}

func renderPeerReviews(_ cliapp.OperationContext, response *researchv1.GetPeerReviewsResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: claimSummary(response.GetClaim())}
	for _, result := range response.GetDispositions() {
		report.Summary = append(report.Summary, fmt.Sprintf("%s · %s", peerReviewDisplayKind(result.GetEvidenceKind()), peerReviewDisplayVerdict(result.GetVerdict())))
	}
	for _, review := range response.GetReviews() {
		input := review.GetInput()
		status := "current"
		if !review.GetCurrent() {
			status = "superseded"
		}
		report.Results = append(report.Results, fmt.Sprintf("%s · %s · %s · %s · %s",
			review.GetReviewId(), status, peerReviewDisplayKind(input.GetEvidenceKind()), peerReviewDisplayVerdict(input.GetVerdict()), catalogDisplayText(input.GetReviewer())),
			"Target SHA-256 "+input.GetTargetSha256(), "Draft SHA-256 "+input.GetDraftSha256(),
			"Reviewed scope · "+catalogDisplayText(input.GetReviewedScope()), "Coverage limits · "+catalogDisplayText(input.GetCoverageLimits()))
		for _, finding := range input.GetFindings() {
			report.Results = append(report.Results, fmt.Sprintf("%s · %s · %s",
				readableClaimEnum("PEER_REVIEW_FINDING_KIND_", finding.GetKind().String()),
				readableClaimEnum("PEER_REVIEW_FINDING_RESOLUTION_", finding.GetResolution().String()),
				catalogDisplayText(finding.GetDescription())))
			if notes := finding.GetResolutionNotes(); notes != "" {
				report.Results = append(report.Results, catalogDisplayText(notes))
			}
		}
	}
	if cursor := response.GetNextAfterReviewId(); cursor != "" {
		report.Summary = append(report.Summary, "Next review page · --after "+cursor)
	}
	return report
}

func peerReviewDisplayKind(kind researchv1.PeerReviewEvidenceKind) string {
	return readableClaimEnum("PEER_REVIEW_EVIDENCE_KIND_", kind.String())
}

func peerReviewDisplayVerdict(verdict researchv1.PeerReviewVerdict) string {
	return readableClaimEnum("PEER_REVIEW_VERDICT_", verdict.String())
}
