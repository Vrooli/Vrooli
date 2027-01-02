package review

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
)

func optionalLearningRevision(op cliapp.OperationContext, name string) (int64, error) {
	raw := op.Flag(name)
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", name, err)
	}
	return value, nil
}

func learningWindow(op cliapp.OperationContext) (int32, error) {
	raw := op.Flag("window-days")
	if raw == "" {
		return 0, nil
	}
	days, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("window-days must be an integer: %w", err)
	}
	return int32(days), nil
}

func (h *handlers) learningCall(op cliapp.OperationContext) (*v.LearningReview, error) {
	days, err := learningWindow(op)
	if err != nil {
		return nil, err
	}
	resp, err := h.client.GetLearningReview(context.Background(), connect.NewRequest(&v.GetLearningReviewRequest{WindowDays: days}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read learning review", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) learningReport(_ cliapp.OperationContext, out *v.LearningReview) cliapp.ListReport {
	summary := []string{fmt.Sprintf("%s to %s. %d completed, %d missing coverage, %d changed scope, %d without estimate, %d unfinished.",
		out.StartDate, out.EndDate, out.Completed, out.MissingCoverage, out.ChangedScope, out.NoEstimate, out.Unfinished)}
	var rows []string
	for _, g := range out.Groups {
		rows = append(rows, fmt.Sprintf("%s — %d eligible over %d days; median %.2f× original estimate", g.Name, len(g.Evidence), g.DistinctDays, g.MedianRatio))
		for _, e := range g.Evidence {
			rows = append(rows, fmt.Sprintf("%s — %d min original, %d min confirmed (work %s, actual %s, confirmation revision %d)",
				e.Title, e.OriginalMinutes, e.ActualMinutes, e.WorkItemId, e.ActualId, e.Revision))
		}
	}
	if out.Offer != nil {
		offer := out.Offer
		rows = append(rows, fmt.Sprintf("Reserve offer %s: %d to %d min (profile revision %d). Covered overrun days: %s.",
			offer.Id, offer.PreviousReserve, offer.OfferedReserve, offer.ProfileRevision, strings.Join(offer.CoveredDates, ", ")))
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Comparable evidence", Results: rows}
}

func (h *handlers) confirmLearningCall(op cliapp.OperationContext) (*v.LearningEvidence, error) {
	a, err := optionalLearningRevision(op, "expected-actual-revision")
	if err != nil {
		return nil, err
	}
	e, err := optionalLearningRevision(op, "expected-evidence-revision")
	if err != nil {
		return nil, err
	}
	in := &v.RecordLearningEvidenceRequest{WorkItemId: op.Flag("work-item-id"), ActualId: op.Flag("actual-id"), Cohort: op.Flag("cohort"),
		ExpectedActualRevision: a, ExpectedEvidenceRevision: e, ChangedScope: op.BoolFlag("changed-scope")}
	resp, err := h.client.RecordLearningEvidence(context.Background(), connect.NewRequest(in))
	if err != nil {
		return nil, cliapp.WrapAPIError("confirm learning evidence", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) confirmLearningReport(_ cliapp.OperationContext, e *v.LearningEvidence) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Saved confirmation revision %d for %s.", e.Revision, e.Title)}}
}

func (h *handlers) decideLearningCall(op cliapp.OperationContext) (*v.LearningDecision, error) {
	days, err := learningWindow(op)
	if err != nil {
		return nil, err
	}
	revision, err := optionalLearningRevision(op, "expected-profile-revision")
	if err != nil {
		return nil, err
	}
	in := &v.DecideLearningAdjustmentRequest{OfferId: op.Flag("offer-id"), Choice: op.Flag("choice"), WindowDays: days,
		ExpectedProfileRevision: revision, IdempotencyKey: op.Flag("idempotency-key")}
	resp, err := h.client.DecideLearningAdjustment(context.Background(), connect.NewRequest(in))
	if err != nil {
		return nil, cliapp.WrapAPIError("decide learning adjustment", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) decideLearningReport(_ cliapp.OperationContext, out *v.LearningDecision) cliapp.MutationReport {
	if out.Choice == "accept" {
		return cliapp.MutationReport{Result: []string{fmt.Sprintf("Future reserve changed from %d to %d minutes.", out.PreviousReserve, out.OfferedReserve)}}
	}
	return cliapp.MutationReport{Result: []string{"Reserve offer dismissed."}}
}
