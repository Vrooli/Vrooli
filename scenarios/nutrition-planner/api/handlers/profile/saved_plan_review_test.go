package profile_test

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	planningv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	planningrpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"
	profilev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile"
	profilerpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile/profile_v1connect"

	eligibilityH "nutrition-planner/handlers/eligibility"
	planningH "nutrition-planner/handlers/planning"
	profileH "nutrition-planner/handlers/profile"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planeligibility"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

// [REQ:WS-007]
func TestSetupReviewUsesSavedPinsAndLeavesPlanAndIntakeUntouched(t *testing.T) {
	db := databasetest.NewSQLite(t)
	for _, schema := range []string{workspace.Schema(), profile.Schema(), planning.Schema(), recipe.Schema(), nutrition.Schema()} {
		_, err := db.Exec(schema)
		require.NoError(t, err)
	}
	ctx := t.Context()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	clock := schedule.NewFake(now)
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	item, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Setup review fixture", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)

	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	methods := []recipe.Method{{ID: "assemble", Name: "Assembly", PreparationMode: "assembly"}}
	tofu, err := recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: item.ID, Name: "Pinned tofu", Methods: methods,
		AllergenEvidence: map[string]string{"soy": string(eligibility.DeclaredPresent)},
	})
	require.NoError(t, err)
	_, err = recipes.Update(ctx, recipe.UpdateInput{
		WorkspaceID: item.ID, ID: tofu.ID, ExpectedRevision: tofu.Revision, Name: "Edited dish", Methods: methods,
		AllergenEvidence: map[string]string{"soy": string(eligibility.DeclaredAbsent)},
	})
	require.NoError(t, err)
	unknown, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: item.ID, Name: "Unknown lunch", Methods: methods})
	require.NoError(t, err)

	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	initial, err := profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: item.ID, Preset: "everything"})
	require.NoError(t, err)
	plans := planning.NewSQLiteRepository(db, clock)
	intakes := nutrition.NewMealIntakeRepository(db)
	date := func(delta int) string { return now.AddDate(0, 0, delta).Format(time.DateOnly) }
	makeMeal := func(delta int, slot string, pinned recipe.Recipe, locked bool) planning.Occurrence {
		return planning.Occurrence{
			Date: date(delta), SlotName: slot, Quantity: "1", Mode: "flexible",
			RecipeID: pinned.ID, RecipeName: pinned.Name, RecipeRevision: pinned.Revision, Locked: locked,
		}
	}
	draft := planning.Draft{Occurrences: []planning.Occurrence{
		makeMeal(-1, "dinner", tofu, false),
		makeMeal(0, "dinner", tofu, false),
		makeMeal(1, "dinner", tofu, true),
		makeMeal(9, "lunch", unknown, false),
	}}
	draftJSON, err := json.Marshal(draft)
	require.NoError(t, err)
	revision, err := plans.Apply(ctx, item.ID, 0, string(draftJSON))
	require.NoError(t, err)
	half, err := decimalx.Parse("0.5")
	require.NoError(t, err)
	require.NoError(t, intakes.Set(ctx, item.ID, revision, nutrition.MealIntake{
		Date: date(0), SlotName: "dinner", RecipeID: tofu.ID, RecipeRevision: tofu.Revision, Quantity: half, RemainingQuantity: half,
	}))
	_, before, err := plans.Get(ctx, item.ID)
	require.NoError(t, err)
	beforeIntakes, err := intakes.List(ctx, item.ID, date(-1), date(9))
	require.NoError(t, err)
	require.Len(t, beforeIntakes, 1)

	reviews := eligibilityH.NewSavedPlanReviews(plans, clock, planeligibility.Scanner{Recipes: recipes, Intakes: intakes})
	router := mux.NewRouter()
	profileH.ModuleWithServices(profiles, workspaces, recipes, nil, reviews).Mount(router)
	planningH.NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil).
		WithSavedPlanReviews(reviews).ModuleWithCoverage(nil).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	profileClient := profilerpc.NewProfileServiceClient(server.Client(), server.URL)
	planningClient := planningrpc.NewPlanningServiceClient(server.Client(), server.URL)

	request := &profilev1.ApplyProfileRequest{
		WorkspaceId: item.ID, ExpectedRevision: &initial.Revision, Preset: "everything", Allergies: []string{"soy"},
	}
	preview, err := profileClient.PreviewProfile(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	impact := preview.Msg.SavedPlanEligibility
	require.NotNil(t, impact)
	require.False(t, impact.Unavailable)
	require.Equal(t, revision, impact.PlanRevision)
	require.Len(t, impact.Findings, 2)
	require.Equal(t, date(1), impact.Findings[0].Date)
	require.Equal(t, "Pinned tofu", impact.Findings[0].RecipeName)
	require.Equal(t, tofu.Revision, impact.Findings[0].RecipeRevision)
	require.Equal(t, "eligible", impact.Findings[0].PreviousStatus)
	require.Equal(t, "ineligible", impact.Findings[0].Status)
	require.True(t, impact.Findings[0].Locked)
	require.Equal(t, "allergen_present", impact.Findings[0].Reasons[0].Code)
	require.Equal(t, date(9), impact.Findings[1].Date)
	require.Equal(t, "needs_information", impact.Findings[1].Status)
	afterPreview, err := profiles.Get(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, initial.Revision, afterPreview.Revision)
	require.Empty(t, afterPreview.Allergies)

	_, err = profileClient.ApplyProfile(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	readback, err := planningClient.GetPlan(ctx, connect.NewRequest(&planningv1.GetPlanRequest{
		WorkspaceId: item.ID, FromDate: date(-1), ToDate: date(9),
	}))
	require.NoError(t, err)
	require.Equal(t, revision, readback.Msg.CurrentRevision)
	require.Len(t, readback.Msg.SavedMealEligibility.Findings, 2)
	require.Empty(t, readback.Msg.SavedMealEligibility.Findings[0].PreviousStatus)
	_, after, err := plans.Get(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, before, after)
	afterIntakes, err := intakes.List(ctx, item.ID, date(-1), date(9))
	require.NoError(t, err)
	require.Equal(t, beforeIntakes, afterIntakes)
}
