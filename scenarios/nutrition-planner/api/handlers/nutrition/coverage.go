package nutrition

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition"
	"nutrition-planner/internal/decimalx"
	internal "nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/supplement"
	"nutrition-planner/internal/timing"
)

func (h *connectHandler) GetCoverage(ctx context.Context, req *connect.Request[v1.GetCoverageRequest]) (*connect.Response[v1.GetCoverageResponse], error) {
	m := req.Msg
	if err := h.scope(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if h.coverage == nil || h.plans == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("meal coverage storage is unavailable"))
	}
	from, fromErr := time.Parse(internal.LocalDateLayout, m.FromDate)
	to, toErr := time.Parse(internal.LocalDateLayout, m.ToDate)
	localDate, localErr := time.Parse(internal.LocalDateLayout, m.LocalDate)
	if fromErr != nil || toErr != nil || localErr != nil || to.Before(from) || to.Sub(from) > 6*24*time.Hour {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("coverage needs valid dates and an ordered range of up to seven days"))
	}
	if m.LocalTime != "" && !supplement.ValidLocalTime(m.LocalTime) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("local_time must be HH:MM"))
	}
	raw := m.GetDraftJson()
	if m.DraftJson == nil {
		_, saved, err := h.plans.Get(ctx, m.WorkspaceId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		raw = saved
	}
	var draft planning.Draft
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &draft); err != nil {
			code := connect.CodeInvalidArgument
			if m.DraftJson == nil {
				code = connect.CodeInternal
			}
			return nil, connect.NewError(code, errors.New("unable to read the selected plan"))
		}
	}
	days, err := h.coverage.AnalyzeAt(ctx, m.WorkspaceId, draft, from, to, localDate, m.LocalTime)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	result := &v1.GetCoverageResponse{}
	for _, day := range days {
		item := &v1.DailyCoverage{Date: day.Date, Planned: coverageToProto(day.Planned), Recorded: coverageToProto(day.Recorded), Expected: coverageToProto(day.Expected)}
		for _, intake := range day.MealIntakes {
			item.MealIntakes = append(item.MealIntakes, mealIntakeToProto(intake))
		}
		for _, intake := range day.PreparedIntakes {
			item.PreparedIntakes = append(item.PreparedIntakes, preparedIntakeToProto(intake))
		}
		result.Days = append(result.Days, item)
	}
	return connect.NewResponse(result), nil
}

func (h *connectHandler) GetRecipeCoverage(ctx context.Context, req *connect.Request[v1.GetRecipeCoverageRequest]) (*connect.Response[v1.GetRecipeCoverageResponse], error) {
	m := req.Msg
	if err := h.scope(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if h.coverage == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("recipe coverage storage is unavailable"))
	}
	quantity, err := parseMealQuantity(m.Quantity, false)
	if err != nil || strings.TrimSpace(m.RecipeId) == "" || m.RecipeRevision < 1 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a pinned recipe and a positive portion quantity are required"))
	}
	result, err := h.coverage.RecipeCoverage(ctx, m.WorkspaceId, m.RecipeId, m.RecipeRevision, quantity)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.GetRecipeCoverageResponse{Coverage: coverageToProto(result)}), nil
}

func (h *connectHandler) SetMealIntake(ctx context.Context, req *connect.Request[v1.SetMealIntakeRequest]) (*connect.Response[v1.SetMealIntakeResponse], error) {
	m := req.Msg
	if err := h.scope(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if h.coverage == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("meal intake storage is unavailable"))
	}
	if _, err := time.Parse(internal.LocalDateLayout, m.Date); err != nil || strings.TrimSpace(m.SlotName) == "" || m.RecipeId == "" || m.RecipeRevision < 1 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a date, slot, and pinned recipe are required"))
	}
	quantity, quantityErr := parseMealQuantity(m.Quantity, false)
	remaining, remainingErr := parseMealQuantity(m.RemainingQuantity, true)
	if quantityErr != nil || remainingErr != nil || (!m.Undo || m.ExpectedIntake != nil) && m.ExpectedPlanRevision < 1 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a saved plan revision, a positive eaten quantity, and an explicit remaining quantity at or above zero are required"))
	}
	row := internal.MealIntake{Date: m.Date, SlotName: m.SlotName, RecipeID: m.RecipeId, RecipeRevision: m.RecipeRevision, Quantity: quantity, RemainingQuantity: remaining}
	eaten, err := eatenMinute(m)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	row.EatenMinute = eaten
	if m.Undo {
		var reviewedRevision int64
		if m.ExpectedIntake != nil {
			reviewedRevision = m.ExpectedPlanRevision
		}
		if err := h.coverage.ChangeMealIntake(ctx, m.WorkspaceId, row, func(repo internal.MealIntakeRepository) error {
			return repo.UndoReviewed(ctx, m.WorkspaceId, reviewedRevision, row)
		}); err != nil {
			return nil, mealIntakeError(err)
		}
		return connect.NewResponse(&v1.SetMealIntakeResponse{}), nil
	}
	var expected *internal.MealIntake
	if base := m.ExpectedIntake; base != nil {
		var before internal.MealIntake
		if base.RecipeId != "" {
			beforeQuantity, beforeErr := parseMealQuantity(base.Quantity, false)
			beforeRemaining, remainingErr := parseMealQuantity(base.RemainingQuantity, true)
			if base.RecipeRevision < 1 || beforeErr != nil || remainingErr != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("the reviewed intake requires a pinned recipe and its recorded portions"))
			}
			before = internal.MealIntake{RecipeID: base.RecipeId, RecipeRevision: base.RecipeRevision, Quantity: beforeQuantity, RemainingQuantity: beforeRemaining}
		}
		expected = &before
	}
	if err := h.coverage.ChangeMealIntake(ctx, m.WorkspaceId, row, func(repo internal.MealIntakeRepository) error {
		return repo.SetReviewed(ctx, m.WorkspaceId, m.ExpectedPlanRevision, row, expected)
	}); err != nil {
		return nil, mealIntakeError(err)
	}
	return connect.NewResponse(&v1.SetMealIntakeResponse{Intake: mealIntakeToProto(row)}), nil
}

func mealIntakeError(err error) error {
	if errors.Is(err, internal.ErrMealIntakeStale) {
		return connect.NewError(connect.CodeAborted, err)
	}
	if errors.Is(err, internal.ErrPreparedIntakeOwnsMeal) {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}

func parseMealQuantity(value string, zeroOK bool) (decimalx.Decimal, error) {
	amount, err := decimalx.Parse(value)
	cmp, cmpErr := decimalx.Compare(amount, decimalx.KnownInt(0))
	if err != nil || cmpErr != nil || cmp < 0 || cmp == 0 && !zeroOK {
		return decimalx.Unknown, errors.New("invalid portion quantity")
	}
	return amount, nil
}

func mealIntakeToProto(item internal.MealIntake) *v1.MealIntake {
	result := &v1.MealIntake{SlotName: item.SlotName, RecipeId: item.RecipeID, RecipeRevision: item.RecipeRevision, Quantity: item.Quantity.String(), RemainingQuantity: item.RemainingQuantity.String()}
	if item.EatenMinute != nil {
		minute := int32(*item.EatenMinute)
		result.EatenMinute = &minute
	}
	return result
}

// eatenMinute resolves when the meal was eaten: the stated minute wins;
// otherwise a log captured on the meal's day near its usual time stands for
// it; anything else stays unknown so it never teaches a wrong time.
func eatenMinute(m *v1.SetMealIntakeRequest) (*int, error) {
	if m.EatenMinute != nil {
		minute := int(*m.EatenMinute)
		if !timing.ValidMinute(minute) {
			return nil, errors.New("eaten_minute must be between 0 and 1439")
		}
		return &minute, nil
	}
	if strings.TrimSpace(m.LoggedAt) == "" {
		return nil, nil
	}
	logged, err := time.Parse(time.RFC3339Nano, m.LoggedAt)
	if err != nil {
		return nil, errors.New("logged_at must be an RFC 3339 time with the device's UTC offset")
	}
	if minute, ok := timing.DefaultEatenMinute(m.SlotName, m.Date, logged); ok {
		return &minute, nil
	}
	return nil, nil
}

func coverageToProto(item internal.CoverageSlice) *v1.CoverageSlice {
	result := &v1.CoverageSlice{Unresolved: item.Unresolved, Contributions: item.Contributions}
	for _, overlap := range item.SupplementOverlaps {
		result.SupplementOverlaps = append(result.SupplementOverlaps, &v1.SupplementOverlap{
			ProductName: overlap.ProductName, MealEntries: overlapEntriesToProto(overlap.MealEntries),
			SupplementEntries: overlapEntriesToProto(overlap.SupplementEntries),
		})
	}
	for _, n := range item.Nutrients {
		row := &v1.CoverageNutrient{NutrientId: n.NutrientID, Unit: n.Unit, Known: n.Known, Complete: n.Complete, Unresolved: n.Unresolved}
		for _, s := range n.Sources {
			row.Sources = append(row.Sources, &v1.CoverageSource{Label: s.Label, Reference: s.Reference, Kind: s.Kind})
		}
		for _, t := range n.Targets {
			row.Targets = append(row.Targets, &v1.CoverageTarget{Lower: t.Lower, Upper: t.Upper, Status: string(t.Status), Reason: t.Reason, Provenance: t.Provenance, Enforcement: t.Enforcement})
		}
		result.Nutrients = append(result.Nutrients, row)
	}
	return result
}

func overlapEntriesToProto(entries []internal.SupplementOverlapEntry) []*v1.SupplementOverlapEntry {
	result := make([]*v1.SupplementOverlapEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, &v1.SupplementOverlapEntry{
			Label: entry.Label, ProductRevisionId: entry.ProductRevisionID, ProductLabel: entry.ProductLabel,
			Quantity: entry.Quantity, Unit: entry.Unit, Scheduled: entry.Scheduled, ScheduledLocalTime: entry.ScheduledLocalTime,
		})
	}
	return result
}
