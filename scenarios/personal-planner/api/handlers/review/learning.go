package review

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
	"personal-planner/internal/estimates"
	"personal-planner/internal/httpx"
	r "personal-planner/internal/review"
	"personal-planner/internal/workspace"
)

func (h *connectHandler) GetLearningReview(ctx context.Context, req *connect.Request[v.GetLearningReviewRequest]) (*connect.Response[v.LearningReview], error) {
	result, err := h.deps.Learning.Get(ctx, req.Msg.WindowDays)
	if err != nil {
		return nil, h.reviewError(err)
	}
	out := &v.LearningReview{StartDate: result.StartDate, EndDate: result.EndDate, RuleVersion: result.RuleVersion, WindowDays: result.WindowDays,
		Completed: result.Completed, MissingCoverage: result.MissingCoverage, ChangedScope: result.ChangedScope, NoEstimate: result.NoEstimate, Unfinished: result.Unfinished}
	for _, group := range result.Groups {
		distinctDays, err := httpx.Int32(group.DistinctDays, "distinct learning days")
		if err != nil {
			return nil, err
		}
		x := &v.LearningGroup{Name: group.Name, DistinctDays: distinctDays, MedianRatio: group.MedianRatio, EnoughEvidence: group.EnoughEvidence}
		for _, e := range group.Evidence {
			x.Evidence = append(x.Evidence, evidenceProto(e))
		}
		out.Groups = append(out.Groups, x)
	}
	for _, candidate := range result.Candidates {
		item := &v.LearningCandidate{WorkItemId: candidate.WorkItemID, Title: candidate.Title, LocalDate: candidate.LocalDate,
			EvidenceRevision: candidate.EvidenceRevision, Cohort: candidate.Cohort, SelectedActualId: candidate.SelectedActualID}
		for _, actual := range candidate.Actuals {
			item.Actuals = append(item.Actuals, &v.LearningCandidateActual{Id: actual.ID, Revision: actual.Revision, ReportedMinutes: actual.ReportedMinutes, LocalDate: actual.LocalDate})
		}
		out.Candidates = append(out.Candidates, item)
	}

	if offer := result.Offer; offer != nil {
		sampleCount, err := httpx.Int32(offer.SampleCount, "learning sample count")
		if err != nil {
			return nil, err
		}
		out.Offer = &v.LearningReserveOffer{Id: offer.ID, Cohort: offer.Cohort, PreviousReserve: offer.PreviousReserve,
			OfferedReserve: offer.OfferedReserve, ProfileRevision: offer.ProfileRevision, SampleCount: sampleCount, CoveredDates: offer.CoveredDates}
	}
	if result.LastDecision != nil {
		out.LastDecision = decisionProto(*result.LastDecision)
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) RecordLearningEvidence(ctx context.Context, req *connect.Request[v.RecordLearningEvidenceRequest]) (*connect.Response[v.LearningEvidence], error) {
	x := req.Msg
	result, err := h.deps.Learning.RecordEvidence(ctx, r.LearningEvidenceInput{WorkItemID: x.WorkItemId, ActualID: x.ActualId, Cohort: x.Cohort,
		ExpectedActualRevision: x.ExpectedActualRevision, ExpectedEvidenceRevision: x.ExpectedEvidenceRevision, ChangedScope: x.ChangedScope})
	if err != nil {
		return nil, h.reviewError(err)
	}
	return connect.NewResponse(evidenceProto(result)), nil
}

func (h *connectHandler) DecideLearningAdjustment(ctx context.Context, req *connect.Request[v.DecideLearningAdjustmentRequest]) (*connect.Response[v.LearningDecision], error) {
	x := req.Msg
	result, err := h.deps.Learning.Decide(ctx, r.LearningDecisionInput{OfferID: x.OfferId, Choice: x.Choice, WindowDays: x.WindowDays,
		ExpectedProfileRevision: x.ExpectedProfileRevision, IdempotencyKey: x.IdempotencyKey})
	if err != nil {
		return nil, h.reviewError(err)
	}
	return connect.NewResponse(decisionProto(result)), nil
}

func evidenceProto(e r.LearningEvidence) *v.LearningEvidence {
	return &v.LearningEvidence{WorkItemId: e.WorkItemID, ActualId: e.ActualID, Title: e.Title, Cohort: e.Cohort, LocalDate: e.LocalDate,
		OriginalMinutes: e.OriginalMinutes, ActualMinutes: e.ActualMinutes, ActualRevision: e.ActualRevision, Revision: e.Revision, ChangedScope: e.ChangedScope}
}

func decisionProto(result r.LearningDecision) *v.LearningDecision {
	return &v.LearningDecision{OfferId: result.OfferID, Choice: result.Choice, Cohort: result.Cohort, PreviousReserve: result.PreviousReserve,
		OfferedReserve: result.OfferedReserve, ProfileRevision: result.ProfileRevision, DecidedAt: result.DecidedAt}
}

func (h *connectHandler) reviewError(err error) error {
	if errors.Is(err, workspace.ErrUnverifiedWorkspacePrincipal) {
		return connect.NewError(connect.CodeUnauthenticated, err)
	}
	var invalid r.ErrLearningInput
	var invalidPadding estimates.ErrInvalidPadding
	var invalidPriorities r.ErrInvalidPriorities
	if errors.As(err, &invalid) || errors.As(err, &invalidPadding) || errors.As(err, &invalidPriorities) {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	var stale r.ErrLearningConflict
	var revision workspace.ErrRevisionConflict
	var paddingConflict estimates.ErrPaddingConflict
	var prioritiesConflict r.ErrPrioritiesConflict
	if errors.As(err, &stale) || errors.As(err, &revision) || errors.As(err, &paddingConflict) || errors.As(err, &prioritiesConflict) {
		return connect.NewError(connect.CodeAborted, err)
	}
	h.deps.Logger.Printf("review: %v", err)
	return connect.NewError(connect.CodeInternal, errors.New("learning review is temporarily unavailable"))
}
