package transport

import (
	"context"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	"google.golang.org/protobuf/types/known/timestamppb"

	"math-research/internal/research"
)

func (h Handler) RecordReviewedClaim(ctx context.Context, req *connect.Request[researchv1.RecordReviewedClaimRequest]) (*connect.Response[researchv1.RecordReviewedClaimResponse], error) {
	input := req.Msg.GetInput()
	priorWork := make([]research.PriorWorkObservation, 0, len(input.GetPriorWork()))
	for i, observation := range input.GetPriorWork() {
		checkedAt, err := claimCheckedAt(observation.GetCheckedAt())
		if err != nil {
			return nil, connectError(fmt.Errorf("prior work observation %d: %w", i+1, err))
		}
		priorWork = append(priorWork, research.PriorWorkObservation{
			Kind:         research.PriorWorkKind(claimEnumName("PRIOR_WORK_KIND_", observation.GetKind().String())),
			Outcome:      research.PriorWorkOutcome(claimEnumName("PRIOR_WORK_OUTCOME_", observation.GetOutcome().String())),
			ReferenceURL: observation.GetReferenceUrl(), CheckedAt: checkedAt,
			Notes: observation.GetNotes(), EvidenceSHA256: observation.GetEvidenceSha256(),
			Source: observation.GetSource(), SearchPacketSHA256: observation.GetSearchPacketSha256(),
			CandidateID: observation.GetCandidateId(), Attribution: observation.GetAttribution(),
		})
	}
	claim, err := h.Service.RecordReviewedClaim(ctx, research.ReviewedClaimInput{
		CatalogSnapshotID: input.GetCatalogSnapshotId(), CatalogReferenceURL: input.GetCatalogReferenceUrl(),
		SourceLocator: input.GetSourceLocator(), SourceVersion: input.GetSourceVersion(),
		SourceDocumentSHA256: input.GetSourceDocumentSha256(), Subproblem: input.GetSubproblem(),
		Statement: input.GetStatement(), Scope: input.GetScope(), OutOfScope: input.GetOutOfScope(),
		Reviewer: input.GetReviewer(), PriorWork: priorWork,
	})
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.RecordReviewedClaimResponse{Claim: claimProto(claim)}), nil
}

func (h Handler) GetReviewedClaim(ctx context.Context, req *connect.Request[researchv1.GetReviewedClaimRequest]) (*connect.Response[researchv1.GetReviewedClaimResponse], error) {
	claim, replays, cursor, err := h.Service.GetReviewedClaim(ctx, req.Msg.GetClaimId(), req.Msg.GetAfterReplayId())
	if err != nil {
		return nil, connectError(err)
	}
	response := &researchv1.GetReviewedClaimResponse{Claim: claimProto(claim), NextAfterReplayId: cursor}
	for _, replay := range replays {
		response.Replays = append(response.Replays, researchReplayProto(replay))
	}
	return connect.NewResponse(response), nil
}

func (h Handler) ListReviewedClaims(ctx context.Context, req *connect.Request[researchv1.ListReviewedClaimsRequest]) (*connect.Response[researchv1.ListReviewedClaimsResponse], error) {
	claims, cursor, err := h.Service.ListReviewedClaims(ctx, req.Msg.GetCatalogSnapshotId(), req.Msg.GetAfterClaimId())
	if err != nil {
		return nil, connectError(err)
	}
	response := &researchv1.ListReviewedClaimsResponse{NextAfterClaimId: cursor}
	for _, claim := range claims {
		response.Claims = append(response.Claims, claimProto(claim))
	}
	return connect.NewResponse(response), nil
}

func (h Handler) RecordResearchReplay(ctx context.Context, req *connect.Request[researchv1.RecordResearchReplayRequest]) (*connect.Response[researchv1.RecordResearchReplayResponse], error) {
	input := req.Msg.GetInput()
	checkedAt, err := claimCheckedAt(input.GetCheckedAt())
	if err != nil {
		return nil, connectError(err)
	}
	artifacts := make([]research.ReplayArtifact, 0, len(input.GetArtifacts()))
	for _, artifact := range input.GetArtifacts() {
		artifacts = append(artifacts, research.ReplayArtifact{
			Role:    research.ReplayArtifactRole(claimEnumName("REPLAY_ARTIFACT_ROLE_", artifact.GetRole().String())),
			Locator: artifact.GetLocator(), SHA256: artifact.GetSha256(),
		})
	}
	replay, err := h.Service.RecordResearchReplay(ctx, research.ResearchReplayInput{
		ClaimID: input.GetClaimId(),
		Kind:    research.ResearchReplayKind(claimEnumName("RESEARCH_REPLAY_KIND_", input.GetKind().String())),
		Outcome: research.ResearchReplayOutcome(claimEnumName("RESEARCH_REPLAY_OUTCOME_", input.GetOutcome().String())),
		Checker: input.GetChecker(), CheckerVersion: input.GetCheckerVersion(), CheckerSHA256: input.GetCheckerSha256(),
		CheckedScope: input.GetCheckedScope(), CoverageLimits: input.GetCoverageLimits(), ReplayCommand: input.GetReplayCommand(),
		Artifacts: artifacts, CheckedAt: checkedAt, Reporter: input.GetReporter(),
	})
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.RecordResearchReplayResponse{Replay: researchReplayProto(replay)}), nil
}

func claimProto(claim research.ReviewedClaim) *researchv1.ReviewedClaim {
	input := claim.Input
	priorWork := make([]*researchv1.PriorWorkObservation, 0, len(input.PriorWork))
	for _, observation := range input.PriorWork {
		priorWork = append(priorWork, &researchv1.PriorWorkObservation{
			Kind:         researchv1.PriorWorkKind(researchv1.PriorWorkKind_value["PRIOR_WORK_KIND_"+strings.ToUpper(string(observation.Kind))]),
			Outcome:      researchv1.PriorWorkOutcome(researchv1.PriorWorkOutcome_value["PRIOR_WORK_OUTCOME_"+strings.ToUpper(string(observation.Outcome))]),
			ReferenceUrl: observation.ReferenceURL, CheckedAt: timestamppb.New(observation.CheckedAt),
			Notes: observation.Notes, EvidenceSha256: observation.EvidenceSHA256,
			Source: observation.Source, SearchPacketSha256: observation.SearchPacketSHA256,
			CandidateId: observation.CandidateID, Attribution: observation.Attribution,
		})
	}
	return &researchv1.ReviewedClaim{
		ClaimId: claim.ID, RecordedAt: timestamppb.New(claim.RecordedAt),
		Input: &researchv1.ReviewedClaimInput{
			CatalogSnapshotId: input.CatalogSnapshotID, CatalogReferenceUrl: input.CatalogReferenceURL,
			SourceLocator: input.SourceLocator, SourceVersion: input.SourceVersion, SourceDocumentSha256: input.SourceDocumentSHA256,
			Subproblem: input.Subproblem, Statement: input.Statement, Scope: input.Scope, OutOfScope: input.OutOfScope,
			Reviewer: input.Reviewer, PriorWork: priorWork,
		},
	}
}

func researchReplayProto(replay research.ResearchReplay) *researchv1.ResearchReplay {
	input := replay.Input
	artifacts := make([]*researchv1.ReplayArtifact, 0, len(input.Artifacts))
	for _, artifact := range input.Artifacts {
		artifacts = append(artifacts, &researchv1.ReplayArtifact{
			Role:    researchv1.ReplayArtifactRole(researchv1.ReplayArtifactRole_value["REPLAY_ARTIFACT_ROLE_"+strings.ToUpper(string(artifact.Role))]),
			Locator: artifact.Locator, Sha256: artifact.SHA256,
		})
	}
	return &researchv1.ResearchReplay{
		ReplayId: replay.ID, RecordedAt: timestamppb.New(replay.RecordedAt),
		Input: &researchv1.ResearchReplayInput{
			ClaimId: input.ClaimID,
			Kind:    researchv1.ResearchReplayKind(researchv1.ResearchReplayKind_value["RESEARCH_REPLAY_KIND_"+strings.ToUpper(string(input.Kind))]),
			Outcome: researchv1.ResearchReplayOutcome(researchv1.ResearchReplayOutcome_value["RESEARCH_REPLAY_OUTCOME_"+strings.ToUpper(string(input.Outcome))]),
			Checker: input.Checker, CheckerVersion: input.CheckerVersion, CheckerSha256: input.CheckerSHA256,
			CheckedScope: input.CheckedScope, CoverageLimits: input.CoverageLimits, ReplayCommand: input.ReplayCommand,
			Artifacts: artifacts, CheckedAt: timestamppb.New(input.CheckedAt), Reporter: input.Reporter,
		},
	}
}

func claimEnumName(prefix, name string) string {
	return strings.ToLower(strings.TrimPrefix(name, prefix))
}

func claimCheckedAt(value *timestamppb.Timestamp) (time.Time, error) {
	if err := value.CheckValid(); err != nil {
		return time.Time{}, fmt.Errorf("%w: invalid checked_at: %v", research.ErrInvalid, err)
	}
	return value.AsTime(), nil
}
