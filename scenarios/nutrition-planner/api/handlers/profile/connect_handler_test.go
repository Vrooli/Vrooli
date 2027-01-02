package profile

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile"
	_ "modernc.org/sqlite"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/starter"
	"nutrition-planner/internal/workspace"
)

// Preview the current catalog before adding test recipes. Catalog growth
// must not obscure missing, duplicated, or misclassified fixture meals.
func starterCounts(t *testing.T, ctx context.Context, h *connectHandler, candidate *v1.ApplyProfileRequest) *v1.PreviewProfileResponse {
	t.Helper()
	preview, err := h.PreviewProfile(ctx, connect.NewRequest(candidate))
	if err != nil {
		t.Fatal(err)
	}
	counts := preview.Msg
	if got, want := int(counts.MatchingMeals+counts.ExcludedMeals+counts.NeedsReviewMeals), len(starter.Available(candidate.WorkspaceId, nil)); got != want {
		t.Fatalf("preview counted %d starters, want %d", got, want)
	}
	return counts
}

func TestApplyProfileCountsRecipesByOneCompleteMethodAndStoredDeviceFunctions(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), profile.Schema(), recipe.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ws, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	h := NewConnectHandler(profile.NewService(profile.NewSQLiteRepository(db, clock)), workspaces, recipes, nil)
	ctx = identity.WithPrincipal(ctx, identity.Principal{Subject: "owner", Verified: true})
	candidate := &v1.ApplyProfileRequest{
		WorkspaceId: ws.ID, Preset: "everything", Appliances: []string{"oven"}, ReplaceKitchenDevices: true, KitchenDevices: []*v1.KitchenDevice{{Id: "range-1", Type: "range", Count: 1, Capacity: "4 burners", Capabilities: []string{"oven"}}},
	}
	base := starterCounts(t, ctx, h, candidate)
	if _, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ws.ID, Name: "Roast", RequiredAppliances: []string{"oven", "slow_cooker"}, Methods: []recipe.Method{
		{ID: "slow-cook", Name: "Slow cook", PreparationMode: "cooking", RequiredAppliances: []string{"slow_cooker"}, RequiredDeviceFunctions: []string{"slow_cook"}},
		{ID: "oven", Name: "Oven", PreparationMode: "cooking", RequiredAppliances: []string{"oven"}, RequiredDeviceFunctions: []string{"oven"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ws.ID, Name: "Pressure", Methods: []recipe.Method{{ID: "pressure", Name: "Pressure", PreparationMode: "cooking", RequiredAppliances: []string{"pressure_cooker"}, RequiredDeviceFunctions: []string{"pressure_cook"}}}}); err != nil {
		t.Fatal(err)
	}
	response, err := h.ApplyProfile(ctx, connect.NewRequest(candidate))
	if err != nil {
		t.Fatal(err)
	}
	// Roast has one viable method. Pressure has none.
	if response.Msg.MatchingMeals != base.MatchingMeals+1 || response.Msg.ExcludedMeals != base.ExcludedMeals+1 || response.Msg.NeedsReviewMeals != base.NeedsReviewMeals {
		t.Fatalf("method eligibility counts=%d matching, %d excluded, %d needs review", response.Msg.MatchingMeals, response.Msg.ExcludedMeals, response.Msg.NeedsReviewMeals)
	}
	if got := response.Msg.Profile.KitchenDevices; len(got) != 1 || got[0].Id != "range-1" || len(got[0].Capabilities) != 1 || got[0].Capabilities[0] != "oven" {
		t.Fatalf("stored device functions were not preserved: %#v", got)
	}
}

// [REQ:WS-007]
func TestApplyProfilePersistsNonDefaultDietaryRulesAndReportsHardExclusions(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), profile.Schema(), recipe.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ws, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	h := NewConnectHandler(profile.NewService(profile.NewSQLiteRepository(db, clock)), workspaces, recipes, nil)
	ctx = identity.WithPrincipal(ctx, identity.Principal{Subject: "owner", Verified: true})
	initialRevision := int64(0)
	candidate := &v1.ApplyProfileRequest{
		WorkspaceId:      ws.ID,
		Preset:           "vegetarian",
		ExcludedGroups:   []string{"soy"},
		Allergies:        []string{"peanut"},
		ExpectedRevision: &initialRevision,
	}
	base := starterCounts(t, ctx, h, candidate)
	for _, item := range []recipe.CreateInput{
		{WorkspaceID: ws.ID, Name: "Meat meal", Groups: []string{"meat"}, AllergenEvidence: map[string]string{"peanut": "declared-absent-within-scope"}},
		{WorkspaceID: ws.ID, Name: "Soy meal", Groups: []string{"soy"}, AllergenEvidence: map[string]string{"peanut": "declared-absent-within-scope"}},
		{WorkspaceID: ws.ID, Name: "Unreviewed lunch", Groups: []string{"beans"}},
		{WorkspaceID: ws.ID, Name: "Reviewed lunch", Groups: []string{"beans"}, AllergenEvidence: map[string]string{"peanut": "declared-absent-within-scope"}},
	} {
		item.Methods = []recipe.Method{{ID: "assemble", Name: "Assemble", PreparationMode: "assembly"}}
		if _, err := recipes.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	preview, err := h.PreviewProfile(ctx, connect.NewRequest(candidate))
	if err != nil {
		t.Fatal(err)
	}
	get := &v1.GetProfileRequest{WorkspaceId: ws.ID}
	if _, err := h.GetProfile(ctx, connect.NewRequest(get)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("preview created a profile: %v", err)
	}
	provisional := `{"setupDraft":{"mealSlots":["breakfast"]}}`
	draft, err := h.SaveProfileDraft(ctx, connect.NewRequest(&v1.SaveProfileDraftRequest{
		WorkspaceId: ws.ID, DraftJson: provisional, ExpectedRevision: &initialRevision,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SaveProfileDraft(ctx, connect.NewRequest(&v1.SaveProfileDraftRequest{
		WorkspaceId: ws.ID, DraftJson: "{}", ExpectedRevision: &initialRevision,
	})); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("stale draft write returned %v", err)
	}
	if _, err := h.PreviewProfile(ctx, connect.NewRequest(candidate)); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("stale preview returned %v", err)
	}
	before, err := h.GetProfile(ctx, connect.NewRequest(get))
	if err != nil || before.Msg.Profile.DraftJson != provisional {
		t.Fatalf("provisional choices were overwritten: %v, %v", before, err)
	}
	document := `{"mealSlots":["breakfast"]}`
	candidate.ExpectedRevision = &draft.Msg.Profile.Revision
	candidate.CompleteSetup = true
	candidate.SetupDraftJson = &document
	response, err := h.ApplyProfile(ctx, connect.NewRequest(candidate))
	if err != nil {
		t.Fatal(err)
	}
	// Meat and soy are excluded. Only the reviewed lunch is eligible.
	if response.Msg.MatchingMeals != base.MatchingMeals+1 || response.Msg.ExcludedMeals != base.ExcludedMeals+2 || response.Msg.NeedsReviewMeals != base.NeedsReviewMeals+1 {
		t.Fatalf("counts=%d matching, %d excluded, %d need review", response.Msg.MatchingMeals, response.Msg.ExcludedMeals, response.Msg.NeedsReviewMeals)
	}
	if preview.Msg.MatchingMeals != response.Msg.MatchingMeals || preview.Msg.ExcludedMeals != response.Msg.ExcludedMeals || preview.Msg.NeedsReviewMeals != response.Msg.NeedsReviewMeals {
		t.Fatalf("preview counts differ from apply: %v versus %v", preview.Msg, response.Msg)
	}
	if response.Msg.Profile.Preset != "vegetarian" || len(response.Msg.Profile.ActiveRules) == 0 || len(response.Msg.Profile.ExcludedGroups) != 1 || response.Msg.Profile.ExcludedGroups[0] != "soy" || len(response.Msg.Profile.Allergies) != 1 || response.Msg.Profile.Allergies[0] != "peanut" {
		t.Fatalf("applied profile did not retain separate preset, exclusion and allergy inputs: %+v", response.Msg.Profile)
	}
	readback, err := h.GetProfile(ctx, connect.NewRequest(&v1.GetProfileRequest{WorkspaceId: ws.ID}))
	if err != nil {
		t.Fatal(err)
	}
	if readback.Msg.Profile.Preset != "vegetarian" || readback.Msg.Profile.Revision != response.Msg.Profile.Revision || len(readback.Msg.Profile.ExcludedGroups) != 1 || readback.Msg.Profile.ExcludedGroups[0] != "soy" || len(readback.Msg.Profile.Allergies) != 1 || readback.Msg.Profile.Allergies[0] != "peanut" {
		t.Fatalf("profile readback lost applied restrictions: %+v", readback.Msg.Profile)
	}
	var setup struct {
		Completed bool     `json:"setupCompleted"`
		MealSlots []string `json:"mealSlots"`
		Draft     any      `json:"setupDraft"`
	}
	if err := json.Unmarshal([]byte(readback.Msg.Profile.DraftJson), &setup); err != nil || !setup.Completed || !slices.Equal(setup.MealSlots, []string{"breakfast"}) || setup.Draft != nil {
		t.Fatalf("profile and final setup were not stored together: %+v, %v", setup, err)
	}
}
