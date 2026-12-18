package main

import (
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	researchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research/research_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func recordReviewedClaim(ctx cliapp.OperationContext) (*researchv1.ReviewedClaim, error) {
	var input researchv1.ReviewedClaimInput
	if err := readClaimInput(ctx.Flag("input"), &input); err != nil {
		return nil, err
	}
	response, err := call(ctx, researchconnect.MathResearchServiceClient.RecordReviewedClaim, &researchv1.RecordReviewedClaimRequest{Input: &input})
	return response.GetClaim(), err
}

func getReviewedClaim(ctx cliapp.OperationContext) (*researchv1.GetReviewedClaimResponse, error) {
	return call(ctx, researchconnect.MathResearchServiceClient.GetReviewedClaim, &researchv1.GetReviewedClaimRequest{
		ClaimId: ctx.Positional("claim-id"), AfterReplayId: ctx.Flag("after"),
	})
}

func listReviewedClaims(ctx cliapp.OperationContext) (*researchv1.ListReviewedClaimsResponse, error) {
	return call(ctx, researchconnect.MathResearchServiceClient.ListReviewedClaims, &researchv1.ListReviewedClaimsRequest{
		CatalogSnapshotId: ctx.Positional("snapshot-id"), AfterClaimId: ctx.Flag("after"),
	})
}

func recordResearchReplay(ctx cliapp.OperationContext) (*researchv1.ResearchReplay, error) {
	var input researchv1.ResearchReplayInput
	if err := readClaimInput(ctx.Flag("input"), &input); err != nil {
		return nil, err
	}
	response, err := call(ctx, researchconnect.MathResearchServiceClient.RecordResearchReplay, &researchv1.RecordResearchReplayRequest{Input: &input})
	return response.GetReplay(), err
}

func readClaimInput(path string, input proto.Message) error {
	data, err := readText(path)
	if err != nil {
		return err
	}
	if err := protojson.Unmarshal([]byte(data), input); err != nil {
		return fmt.Errorf("decode %q: %w", path, err)
	}
	return nil
}

func claimSummary(claim *researchv1.ReviewedClaim) []string {
	input := claim.GetInput()
	return []string{
		claim.GetClaimId(), catalogDisplayText(input.GetSubproblem()), catalogDisplayText(input.GetSourceVersion()),
		catalogDisplayText(input.GetSourceLocator()), input.GetCatalogSnapshotId(),
	}
}

func renderReviewedClaim(_ cliapp.OperationContext, response *researchv1.GetReviewedClaimResponse) cliapp.ListReport {
	claim := response.GetClaim()
	input := claim.GetInput()
	report := cliapp.ListReport{Summary: claimSummary(claim), Results: []string{
		catalogDisplayText(input.GetStatement()),
		"Scope: " + catalogDisplayText(input.GetScope()),
		"Out of scope: " + catalogDisplayText(input.GetOutOfScope()),
	}}
	for _, observation := range input.GetPriorWork() {
		source := observation.GetSource()
		if attribution := observation.GetAttribution(); attribution != "" {
			source += " · " + strings.ReplaceAll(attribution, "_", " ")
		}
		label := readableClaimEnum("PRIOR_WORK_KIND_", observation.GetKind().String())
		if source != "" {
			label += " · " + catalogDisplayText(source)
		}
		report.Results = append(report.Results, fmt.Sprintf("%s / %s (%s): %s",
			label,
			readableClaimEnum("PRIOR_WORK_OUTCOME_", observation.GetOutcome().String()),
			catalogDisplayText(observation.GetReferenceUrl()), catalogDisplayText(observation.GetNotes())))
	}
	for _, replay := range response.GetReplays() {
		result := replay.GetInput()
		report.Results = append(report.Results, fmt.Sprintf("%s (%s, %s): %s. Coverage limits: %s",
			replay.GetReplayId(), readableClaimEnum("RESEARCH_REPLAY_KIND_", result.GetKind().String()),
			readableClaimEnum("RESEARCH_REPLAY_OUTCOME_", result.GetOutcome().String()),
			catalogDisplayText(result.GetCheckedScope()), catalogDisplayText(result.GetCoverageLimits())))
	}
	if cursor := response.GetNextAfterReplayId(); cursor != "" {
		report.Summary = append(report.Summary, "Next replay page: --after "+cursor)
	}
	return report
}

func renderReviewedClaims(_ cliapp.OperationContext, response *researchv1.ListReviewedClaimsResponse) cliapp.ListReport {
	var report cliapp.ListReport
	for _, claim := range response.GetClaims() {
		report.Results = append(report.Results, strings.Join(claimSummary(claim), " · "))
	}
	if cursor := response.GetNextAfterClaimId(); cursor != "" {
		report.Summary = append(report.Summary, "Next claim page: --after "+cursor)
	}
	return report
}

func readableClaimEnum(prefix, name string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(name, prefix)), "_", " ")
}
