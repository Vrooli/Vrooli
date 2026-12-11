package planning

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/jobs"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/routine"
)

func (h *connectHandler) RecurringGenerator(routines routine.Repository) jobs.WeeklyDraftGenerator {
	return func(ctx context.Context, workspaceID string, dates []string) (string, int64, error) {
		base, existing, err := h.plans.Get(ctx, workspaceID)
		if err != nil {
			return "", 0, err
		}
		var accepted internal.Draft
		if existing != "" {
			if err := json.Unmarshal([]byte(existing), &accepted); err != nil {
				return "", 0, err
			}
		}
		var selected struct {
			MealSlots []string `json:"mealSlots"`
		}
		if h.profiles != nil {
			p, profileErr := h.profiles.Get(ctx, workspaceID)
			var missing profile.ErrNotFound
			if profileErr != nil && !errors.As(profileErr, &missing) {
				return "", 0, profileErr
			}
			// Onboarding drafts are optional and older drafts may omit slots.
			_ = json.Unmarshal([]byte(p.DraftJSON), &selected)
		}
		templates, err := routines.List(ctx, workspaceID)
		if err != nil {
			return "", 0, err
		}
		generated, err := routine.Generate(templates, dates[0], dates[len(dates)-1])
		if err != nil {
			return "", 0, err
		}
		slots := weeklySlots(dates, accepted.Occurrences, generated, selected.MealSlots)
		response, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{
			WorkspaceId: workspaceID, MealSlots: slots, UseProfilePriorities: true,
		}))
		if err != nil {
			return "", 0, err
		}
		if response.Msg.CurrentRevision != base {
			return "", 0, errors.New("plan changed while generating the weekly draft")
		}
		return response.Msg.DraftJson, base, nil
	}
}

func weeklySlots(dates []string, accepted []internal.Occurrence, routines []routine.Occurrence, selected []string) []*v1.MealSlot {
	var slots []*v1.MealSlot
	for _, date := range dates {
		seen := map[string]bool{}
		add := func(slot *v1.MealSlot) {
			key := strings.ToLower(slot.SlotName)
			if !seen[key] {
				seen[key] = true
				slots = append(slots, slot)
			}
		}
		for _, meal := range accepted {
			if meal.Date != date {
				continue
			}
			slot := &v1.MealSlot{Date: date, SlotName: meal.SlotName, Mode: meal.Mode, Quantity: meal.Quantity}
			if meal.Locked {
				slot.LockedRecipeId = meal.RecipeID
			}
			add(slot)
		}
		for _, meal := range routines {
			if meal.Date != date {
				continue
			}
			slot := &v1.MealSlot{Date: date, SlotName: meal.SlotName, Mode: meal.Mode, Quantity: meal.Quantity.String()}
			if meal.Mode == "fixed" {
				slot.LockedRecipeId = meal.RecipeID
			}
			add(slot)
		}
		for _, name := range selected {
			if name == "breakfast" || name == "lunch" || name == "dinner" {
				add(&v1.MealSlot{Date: date, SlotName: name, Mode: "flexible", Quantity: "1"})
			}
		}
		if len(seen) == 0 {
			add(&v1.MealSlot{Date: date, SlotName: "dinner", Mode: "flexible", Quantity: "1"})
		}
	}
	return slots
}
