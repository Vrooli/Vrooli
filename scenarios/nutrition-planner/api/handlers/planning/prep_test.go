package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

func TestPrepPlanPersistsAndShopsForLeftoversOnTheSourceDate(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), internal.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	owner, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Test", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	active, passive, reheat := int32(7), int32(0), int32(1)
	item, err := recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: owner.ID, Name: "Bean salad", CanonicalYield: "2", ServingUnit: "bowls",
		Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "400", Unit: "g"}},
		Methods: []recipe.Method{{
			ID: "assembly", Name: "Cold assembly", PreparationMode: "assembly", Batchable: true, ReheatMinutes: &reheat,
			Steps: []recipe.MethodStep{
				{ID: "mix", Instruction: "Mix beans", Inputs: []string{"beans"}, Outputs: []string{"mixed"}, ActiveMinutes: &active, PassiveMinutes: &passive},
				{ID: "serve", Instruction: "Serve", Inputs: []string{"mixed"}, ActiveMinutes: &passive, PassiveMinutes: &passive},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspaces, recipes, nil, plans, nil, nil, nil)
	const source, consumer = "2026-11-30", "2026-12-02"
	draft, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: owner.ID, Dates: []string{source, consumer}}))
	if err != nil {
		t.Fatal(err)
	}
	var generated draftWithPrep
	if err := json.Unmarshal([]byte(draft.Msg.DraftJson), &generated); err != nil {
		t.Fatal(err)
	}
	if len(generated.Occurrences) != 2 || generated.Occurrences[1].LeftoverSourceDate != source || generated.Prep.SavingsMinutes != 7 {
		t.Fatalf("generated preview didn't link or calculate the batch: %+v", generated)
	}
	req := connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: owner.ID, ExpectedRevision: 0, DraftJson: draft.Msg.DraftJson})
	for range 2 {
		applied, err := h.ApplyPlan(ctx, req)
		if err != nil || applied.Msg.Revision != 1 {
			t.Fatalf("same apply must persist one revision: %v, %v", applied, err)
		}
	}
	read, err := h.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: owner.ID, FromDate: consumer, ToDate: consumer}))
	if err != nil {
		t.Fatal(err)
	}
	var saved draftWithPrep
	if err := json.Unmarshal([]byte(read.Msg.DraftJson), &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Occurrences) != 1 || saved.Occurrences[0].RecipeID != item.ID || saved.Prep.Days[0].Meals[0].LeftoverFrom.Date != source {
		t.Fatalf("saved read lost the cross-range source: %+v", saved)
	}
	for _, date := range []string{source, consumer} {
		lines, err := h.GetShoppingPreview(ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{WorkspaceId: owner.ID, ExpectedRevision: 1, FromDate: date, ToDate: date}))
		if err != nil {
			t.Fatal(err)
		}
		if date == source && (len(lines.Msg.Lines) != 1 || lines.Msg.Lines[0].Need != "400 g") {
			t.Fatalf("source date should shop once for both servings: %+v", lines.Msg.Lines)
		}
		if date == consumer && len(lines.Msg.Lines) != 0 {
			t.Fatalf("consumer date must not add raw ingredients: %+v", lines.Msg.Lines)
		}
	}
	replacement, err := recipes.Create(ctx, recipe.CreateInput{
		WorkspaceID: owner.ID, Name: "Citrus salad", CanonicalYield: "2",
		Methods: []recipe.Method{{ID: "assembly", Name: "Assembly", PreparationMode: "assembly",
			Steps: []recipe.MethodStep{{ID: "mix", Instruction: "Mix", ActiveMinutes: &reheat, PassiveMinutes: &passive}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	swap, err := h.PreviewSwap(ctx, connect.NewRequest(&v1.PreviewSwapRequest{
		WorkspaceId: owner.ID, ExpectedRevision: 1, Date: source, SlotName: "dinner", ReplacementRecipeId: replacement.ID,
	}))
	if err != nil {
		t.Fatal(err)
	}
	var review struct {
		internal.SwapPreview
		PrepChanges []prepDayImpact
	}
	if err := json.Unmarshal([]byte(swap.Msg.PreviewJson), &review); err != nil {
		t.Fatal(err)
	}
	if len(review.PrepChanges) != 2 || review.PrepChanges[0].Before.ActiveMinutes != 10 ||
		review.PrepChanges[0].After.ActiveMinutes != 3 || review.PrepChanges[1].After.ActiveMinutes != 9 {
		t.Fatalf("swap effects must include source and later prep: %+v", review.PrepChanges)
	}
	payload, err := json.Marshal(review.Draft)
	if err != nil {
		t.Fatal(err)
	}
	applied, err := h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: owner.ID, ExpectedRevision: 1, DraftJson: string(payload)}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(applied.Msg.PlanJson, "prep-impact:") {
		t.Fatalf("accepted plan retained preview-only inputs: %s", applied.Msg.PlanJson)
	}
	after, err := h.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: owner.ID, FromDate: source, ToDate: consumer}))
	if err != nil || strings.Contains(after.Msg.DraftJson, "prep-impact:") {
		t.Fatalf("reopened plan retained obsolete preview inputs: %v, %v", after, err)
	}

}
