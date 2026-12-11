package eligibility

import (
	"context"
	"encoding/json"
	"time"

	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/shared"

	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/planeligibility"
	"nutrition-planner/internal/planning"
)

type savedPlanReader interface {
	Get(context.Context, string) (int64, string, error)
}

// SavedPlanReviews maps the shared eligibility scanner to transport evidence.
// It never accepts a draft of replacement meals or writes to the saved plan.
type SavedPlanReviews struct {
	plans   savedPlanReader
	clock   schedule.Clock
	scanner planeligibility.Scanner
}

func NewSavedPlanReviews(plans savedPlanReader, clock schedule.Clock, scanner planeligibility.Scanner) *SavedPlanReviews {
	return &SavedPlanReviews{plans: plans, clock: clock, scanner: scanner}
}

func (r *SavedPlanReviews) Preview(ctx context.Context, workspaceID string, current, proposed eligibility.Profile) *v1.SavedPlanAssessment {
	revision, raw, err := r.plans.Get(ctx, workspaceID)
	if err != nil {
		return &v1.SavedPlanAssessment{Unavailable: true}
	}
	if revision == 0 {
		return &v1.SavedPlanAssessment{}
	}
	var draft planning.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return &v1.SavedPlanAssessment{PlanRevision: revision, Unavailable: true}
	}
	return r.Assess(ctx, workspaceID, revision, draft.Occurrences, &current, proposed)
}

func (r *SavedPlanReviews) Assess(ctx context.Context, workspaceID string, revision int64, occurrences []planning.Occurrence, current *eligibility.Profile, proposed eligibility.Profile) *v1.SavedPlanAssessment {
	result := &v1.SavedPlanAssessment{PlanRevision: revision}
	findings, err := r.scanner.Scan(ctx, planeligibility.Request{
		WorkspaceID: workspaceID, Occurrences: occurrences,
		Today:   r.clock.Now().In(time.Local).Format(time.DateOnly),
		Current: current, Proposed: proposed,
	})
	if err != nil {
		result.Unavailable = true
		return result
	}
	for _, finding := range findings {
		entry := &v1.SavedMealFinding{
			Date: finding.Slot.Date, SlotName: finding.Slot.Slot,
			RecipeId: finding.Recipe.ID, RecipeRevision: finding.Recipe.Revision,
			RecipeName: finding.RecipeName, Locked: finding.Locked,
			Status: string(finding.Status), PreviousStatus: string(finding.PreviousStatus),
		}
		for _, reason := range finding.Reasons {
			entry.Reasons = append(entry.Reasons, &v1.SavedMealReason{
				Code: reason.Code, Rule: reason.Rule, Reference: reason.Reference,
				Message: reason.Message, ViableMethodIds: reason.ViableMethodIDs, MethodId: reason.MethodID,
			})
		}
		result.Findings = append(result.Findings, entry)
	}
	return result
}
