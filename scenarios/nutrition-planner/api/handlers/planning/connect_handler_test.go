package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	nutritionhandler "nutrition-planner/handlers/nutrition"
	supplementhandler "nutrition-planner/handlers/supplement"
	workspacehandler "nutrition-planner/handlers/workspace"
	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/feedback"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/money"
	internalnutrition "nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
	internalsupplement "nutrition-planner/internal/supplement"
	"nutrition-planner/internal/workspace"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	nutritionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition"
	nutritionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition/nutrition_v1connect"
	planningv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	planningconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"
	supplementv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/supplement"
	supplementconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/supplement/supplement_v1connect"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
	_ "modernc.org/sqlite"
)

func TestGetPlanReadsLocalWorkspaceWithoutIdentity(t *testing.T) {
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
	ownerWorkspace, err := workspaces.Create(context.Background(), workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	soup, err := recipes.Create(context.Background(), recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Soup"})
	if err != nil {
		t.Fatal(err)
	}
	rice, err := recipes.Create(context.Background(), recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Rice"})
	if err != nil {
		t.Fatal(err)
	}
	repository := internal.NewSQLiteRepository(db, clock)
	draft := internal.Draft{RunID: "read-model-test", Occurrences: []internal.Occurrence{
		{Date: "2026-10-03", SlotName: "dinner", RecipeID: soup.ID, RecipeRevision: soup.Revision, RecipeName: soup.Name},
		{Date: "2026-10-04", SlotName: "dinner", RecipeID: rice.ID, RecipeRevision: rice.Revision, RecipeName: rice.Name},
	}}
	raw, _ := json.Marshal(draft)
	if _, err := repository.Apply(context.Background(), ownerWorkspace.ID, 0, string(raw)); err != nil {
		t.Fatal(err)
	}
	handler := NewConnectHandler(workspaces, recipes, nil, repository, nil, nil, nil)
	request := connect.NewRequest(&planningv1.GetPlanRequest{WorkspaceId: ownerWorkspace.ID, FromDate: "2026-10-03", ToDate: "2026-10-03"})
	response, err := handler.GetPlan(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	var got internal.Draft
	if err := json.Unmarshal([]byte(response.Msg.DraftJson), &got); err != nil {
		t.Fatal(err)
	}
	if !response.Msg.HasPlan || response.Msg.CurrentRevision != 1 || len(got.Occurrences) != 1 || got.Occurrences[0].Date != "2026-10-03" || got.Occurrences[0].RecipeRevision != soup.Revision {
		t.Fatalf("response=%+v draft=%+v", response.Msg, got)
	}
	other := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "unrelated-caller", Verified: true})
	if _, err := handler.GetPlan(other, request); err != nil {
		t.Fatalf("caller identity must not select or gate the local workspace: %v", err)
	}
}

func TestPlanningConnectRejectsForeignRecipeOccurrencesWithoutMutation(t *testing.T) {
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
	local, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Local", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Foreign", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	foreignRecipe, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: foreign.ID, Name: "FOREIGN SECRET DINNER"})
	if err != nil {
		t.Fatal(err)
	}
	localRecipe, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: local.ID, Name: "Local dinner"})
	if err != nil {
		t.Fatal(err)
	}
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspaces, recipes, nil, plans, nil, nil, nil)
	path, serviceHandler := planningconnect.NewPlanningServiceHandler(h)
	mux := http.NewServeMux()
	mux.Handle(path, serviceHandler)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := planningconnect.NewPlanningServiceClient(server.Client(), server.URL)

	localDraft, err := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-10-20", SlotName: "dinner", RecipeID: localRecipe.ID, RecipeRevision: localRecipe.Revision, RecipeName: localRecipe.Name}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ApplyPlan(ctx, connect.NewRequest(&planningv1.ApplyPlanRequest{WorkspaceId: local.ID, ExpectedRevision: 0, DraftJson: string(localDraft)})); err != nil {
		t.Fatalf("same-workspace recipe occurrence apply: %v", err)
	}
	if _, err := recipes.Update(ctx, recipe.UpdateInput{WorkspaceID: local.ID, ID: localRecipe.ID, ExpectedRevision: localRecipe.Revision, Name: "Local dinner updated"}); err != nil {
		t.Fatalf("same-workspace recipe revision update: %v", err)
	}
	if _, err := client.GetPlan(ctx, connect.NewRequest(&planningv1.GetPlanRequest{WorkspaceId: local.ID, FromDate: "2026-10-20", ToDate: "2026-10-20"})); err != nil {
		t.Fatalf("same-workspace pinned historical revision read: %v", err)
	}
	// Establish normal same-workspace success and ownerless access for both workspaces.
	foreignDraft, err := json.Marshal(internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-10-20", SlotName: "dinner", RecipeID: foreignRecipe.ID, RecipeRevision: foreignRecipe.Revision, RecipeName: foreignRecipe.Name}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ApplyPlan(ctx, connect.NewRequest(&planningv1.ApplyPlanRequest{WorkspaceId: foreign.ID, ExpectedRevision: 0, DraftJson: string(foreignDraft)})); err != nil {
		t.Fatalf("same-workspace recipe occurrence apply: %v", err)
	}
	if _, err := client.GetPlan(ctx, connect.NewRequest(&planningv1.GetPlanRequest{WorkspaceId: foreign.ID, FromDate: "2026-10-20", ToDate: "2026-10-20"})); err != nil {
		t.Fatalf("ownerless same-workspace read: %v", err)
	}

	// A legacy/corrupt persisted row can outlive the write guard. GetPlan must
	// reject it before serializing the foreign recipe name to the caller.
	foreignPlan := internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-10-21", SlotName: "dinner", RecipeID: foreignRecipe.ID, RecipeName: foreignRecipe.Name}}}
	foreignPlanJSON, _ := json.Marshal(foreignPlan)
	if _, err := plans.Apply(ctx, local.ID, 1, string(foreignPlanJSON)); err != nil {
		t.Fatal(err)
	}
	beforeLocalRevision, beforeLocalRaw, err := plans.Get(ctx, local.ID)
	if err != nil {
		t.Fatal(err)
	}
	beforeForeignRevision, beforeForeignRaw, err := plans.Get(ctx, foreign.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, readErr := client.GetPlan(ctx, connect.NewRequest(&planningv1.GetPlanRequest{WorkspaceId: local.ID, FromDate: "2026-10-21", ToDate: "2026-10-21"}))
	if readErr == nil || got != nil {
		t.Fatalf("foreign nested recipe read response=%v err=%v, want rejection", got, readErr)
	}
	if strings.Contains(readErr.Error(), foreignRecipe.Name) {
		t.Fatalf("foreign recipe content disclosed in error: %v", readErr)
	}

	// Foreign occurrences must be rejected whether the selected revision is
	// missing (legacy shape), pinned on the occurrence, or captured separately.
	foreignWriteCases := []struct {
		name  string
		draft internal.Draft
	}{
		{name: "unversioned occurrence", draft: internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-10-22", SlotName: "dinner", RecipeID: foreignRecipe.ID, RecipeName: foreignRecipe.Name}}}},
		{name: "pinned occurrence revision", draft: internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-10-22", SlotName: "dinner", RecipeID: foreignRecipe.ID, RecipeRevision: foreignRecipe.Revision, RecipeName: foreignRecipe.Name}}}},
		{name: "captured recipe revision", draft: internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-10-22", SlotName: "dinner", RecipeID: foreignRecipe.ID, RecipeRevision: foreignRecipe.Revision, RecipeName: foreignRecipe.Name}}, InputReferences: []string{fmt.Sprintf("recipe:%s:%d", foreignRecipe.ID, foreignRecipe.Revision)}}},
		{name: "unresolved foreign candidate", draft: internal.Draft{Unresolved: []internal.Unresolved{{Date: "2026-10-22", CandidateIDs: []string{foreignRecipe.ID}}}}},
	}
	for _, tc := range foreignWriteCases {
		t.Run(tc.name, func(t *testing.T) {
			writeDraft, err := json.Marshal(tc.draft)
			if err != nil {
				t.Fatal(err)
			}
			writeResponse, writeErr := client.ApplyPlan(ctx, connect.NewRequest(&planningv1.ApplyPlanRequest{WorkspaceId: local.ID, ExpectedRevision: beforeLocalRevision, DraftJson: string(writeDraft)}))
			if writeErr == nil || writeResponse != nil {
				t.Fatalf("foreign nested recipe write response=%v err=%v, want rejection", writeResponse, writeErr)
			}
			if strings.Contains(writeErr.Error(), foreignRecipe.Name) {
				t.Fatalf("foreign recipe content disclosed in write error: %v", writeErr)
			}
		})
	}
	afterLocalRevision, afterLocalRaw, err := plans.Get(ctx, local.ID)
	if err != nil {
		t.Fatal(err)
	}
	afterForeignRevision, afterForeignRaw, err := plans.Get(ctx, foreign.ID)
	if err != nil {
		t.Fatal(err)
	}
	if beforeLocalRevision != afterLocalRevision || beforeLocalRaw != afterLocalRaw || beforeForeignRevision != afterForeignRevision || beforeForeignRaw != afterForeignRaw {
		t.Fatalf("foreign reference changed persisted plans: local %d/%s -> %d/%s; foreign %d/%s -> %d/%s", beforeLocalRevision, beforeLocalRaw, afterLocalRevision, afterLocalRaw, beforeForeignRevision, beforeForeignRaw, afterForeignRevision, afterForeignRaw)
	}
	candidateDraft, _ := json.Marshal(internal.Draft{Unresolved: []internal.Unresolved{{Date: "2026-10-23", CandidateIDs: []string{foreignRecipe.ID}}}})
	if _, err := plans.Apply(ctx, local.ID, afterLocalRevision, string(candidateDraft)); err != nil {
		t.Fatal(err)
	}
	beforeCandidateLocalRevision, beforeCandidateLocalRaw, err := plans.Get(ctx, local.ID)
	if err != nil {
		t.Fatal(err)
	}
	beforeCandidateForeignRevision, beforeCandidateForeignRaw, err := plans.Get(ctx, foreign.ID)
	if err != nil {
		t.Fatal(err)
	}
	candidateResponse, candidateErr := client.GetPlan(ctx, connect.NewRequest(&planningv1.GetPlanRequest{WorkspaceId: local.ID, FromDate: "2026-10-23", ToDate: "2026-10-23"}))
	if candidateErr == nil || candidateResponse != nil {
		t.Fatalf("foreign unresolved candidate read response=%v err=%v, want rejection", candidateResponse, candidateErr)
	}
	if strings.Contains(candidateErr.Error(), foreignRecipe.Name) {
		t.Fatalf("foreign recipe content disclosed in unresolved candidate error: %v", candidateErr)
	}
	afterCandidateLocalRevision, afterCandidateLocalRaw, err := plans.Get(ctx, local.ID)
	if err != nil {
		t.Fatal(err)
	}
	afterCandidateForeignRevision, afterCandidateForeignRaw, err := plans.Get(ctx, foreign.ID)
	if err != nil {
		t.Fatal(err)
	}
	if beforeCandidateLocalRevision != afterCandidateLocalRevision || beforeCandidateLocalRaw != afterCandidateLocalRaw || beforeCandidateForeignRevision != afterCandidateForeignRevision || beforeCandidateForeignRaw != afterCandidateForeignRaw {
		t.Fatalf("foreign unresolved candidate read mutated plans: local %d/%s -> %d/%s; foreign %d/%s -> %d/%s", beforeCandidateLocalRevision, beforeCandidateLocalRaw, afterCandidateLocalRevision, afterCandidateLocalRaw, beforeCandidateForeignRevision, beforeCandidateForeignRaw, afterCandidateForeignRevision, afterCandidateForeignRaw)
	}
}

func TestPreviewSwapChangesOnlyRequestedPersistedSlotAndRejectsStaleRevision(t *testing.T) {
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
	ctx := context.Background()
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ownerWorkspace, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	original, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Soup"})
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Rice"})
	if err != nil {
		t.Fatal(err)
	}
	repository := internal.NewSQLiteRepository(db, clock)
	draft := internal.Draft{RunID: "slot-swap", Occurrences: []internal.Occurrence{
		{Date: "2026-10-03", SlotName: "breakfast", RecipeID: original.ID, RecipeRevision: original.Revision, RecipeName: original.Name},
		{Date: "2026-10-03", SlotName: "dinner", RecipeID: original.ID, RecipeRevision: original.Revision, RecipeName: original.Name, Locked: true},
	}}
	raw, _ := json.Marshal(draft)
	if revision, err := repository.Apply(ctx, ownerWorkspace.ID, 0, string(raw)); err != nil || revision != 1 {
		t.Fatalf("seed revision=%d err=%v", revision, err)
	}
	handler := NewConnectHandler(workspaces, recipes, nil, repository, nil, nil, nil)
	authorized := identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true})
	_, err = handler.PreviewSwap(authorized, connect.NewRequest(&planningv1.PreviewSwapRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, Date: "2026-10-03", SlotName: "breakfast", ReplacementRecipeId: original.ID}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "already planned") {
		t.Fatalf("identical swap error=%v, want an explicit no-change rejection", err)
	}
	response, err := handler.PreviewSwap(authorized, connect.NewRequest(&planningv1.PreviewSwapRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, Date: "2026-10-03", SlotName: "breakfast", ReplacementRecipeId: replacement.ID}))
	if err != nil {
		t.Fatal(err)
	}
	var preview internal.SwapPreview
	if err := json.Unmarshal([]byte(response.Msg.PreviewJson), &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Changes) != 1 || preview.Changes[0].SlotName != "breakfast" || preview.Draft.Occurrences[0].RecipeID != replacement.ID || preview.Draft.Occurrences[1].RecipeID != original.ID || !preview.Draft.Occurrences[1].Locked {
		t.Fatalf("preview changed a sibling slot or lost its lock: %+v", preview)
	}
	_, err = handler.PreviewSwap(authorized, connect.NewRequest(&planningv1.PreviewSwapRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 0, Date: "2026-10-03", SlotName: "breakfast", ReplacementRecipeId: replacement.ID}))
	if connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("stale preview error=%v, want aborted", err)
	}
}

func TestPreviewSwapRejectsChangedCapturedRecipeInputs(t *testing.T) {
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
	ctx := context.Background()
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ownerWorkspace, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	original, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Original soup"})
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Rice"})
	if err != nil {
		t.Fatal(err)
	}
	repository := internal.NewSQLiteRepository(db, clock)
	draft := internal.Draft{RunID: "captured-recipe-input", InputReferences: []string{fmt.Sprintf("recipe:%s:%d", original.ID, original.Revision)}, Occurrences: []internal.Occurrence{{Date: "2026-10-03", SlotName: "dinner", RecipeID: original.ID, RecipeRevision: original.Revision, RecipeName: original.Name}}}
	raw, _ := json.Marshal(draft)
	if _, err := repository.Apply(ctx, ownerWorkspace.ID, 0, string(raw)); err != nil {
		t.Fatal(err)
	}
	if _, err := recipes.Update(ctx, recipe.UpdateInput{WorkspaceID: ownerWorkspace.ID, ID: original.ID, ExpectedRevision: original.Revision, Name: "Original soup revised"}); err != nil {
		t.Fatal(err)
	}
	handler := NewConnectHandler(workspaces, recipes, nil, repository, nil, nil, nil)
	authorized := identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true})
	_, err = handler.PreviewSwap(authorized, connect.NewRequest(&planningv1.PreviewSwapRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, Date: "2026-10-03", SlotName: "dinner", ReplacementRecipeId: replacement.ID}))
	if connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("preview must reject its changed captured recipe input, got %v", err)
	}
}

func TestPreviewSwapPinsReplacementRecipeThroughApply(t *testing.T) {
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
	ctx := context.Background()
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ownerWorkspace, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	original, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Original soup"})
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Rice"})
	if err != nil {
		t.Fatal(err)
	}
	repository := internal.NewSQLiteRepository(db, clock)
	draft := internal.Draft{RunID: "new-replacement-input", Occurrences: []internal.Occurrence{{Date: "2026-10-03", SlotName: "dinner", RecipeID: original.ID, RecipeRevision: original.Revision, RecipeName: original.Name}}}
	raw, _ := json.Marshal(draft)
	if _, err := repository.Apply(ctx, ownerWorkspace.ID, 0, string(raw)); err != nil {
		t.Fatal(err)
	}
	handler := NewConnectHandler(workspaces, recipes, nil, repository, nil, nil, nil)
	authorized := identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true})
	response, err := handler.PreviewSwap(authorized, connect.NewRequest(&planningv1.PreviewSwapRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, Date: "2026-10-03", SlotName: "dinner", ReplacementRecipeId: replacement.ID}))
	if err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Draft internal.Draft `json:"draft"`
	}
	if err := json.Unmarshal([]byte(response.Msg.PreviewJson), &preview); err != nil {
		t.Fatal(err)
	}
	expectedReference := fmt.Sprintf("recipe:%s:%d", replacement.ID, replacement.Revision)
	found := false
	for _, ref := range preview.Draft.InputReferences {
		if ref == expectedReference {
			found = true
		}
	}
	if !found {
		t.Fatalf("replacement recipe revision not pinned in swap draft: %+v", preview.Draft.InputReferences)
	}
	if _, err := recipes.Update(ctx, recipe.UpdateInput{WorkspaceID: ownerWorkspace.ID, ID: replacement.ID, ExpectedRevision: replacement.Revision, Name: "Rice revised"}); err != nil {
		t.Fatal(err)
	}
	previewJSON, _ := json.Marshal(preview.Draft)
	_, err = handler.ApplyPlan(authorized, connect.NewRequest(&planningv1.ApplyPlanRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, DraftJson: string(previewJSON)}))
	if connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("apply must reject a replacement recipe changed after preview, got %v", err)
	}
	currentRevision, currentRaw, err := repository.Get(ctx, ownerWorkspace.ID)
	var current internal.Draft
	if err == nil {
		err = json.Unmarshal([]byte(currentRaw), &current)
	}
	if err != nil || currentRevision != 1 || current.Occurrences[0].RecipeID != original.ID {
		t.Fatalf("stale replacement preview changed the persisted plan: revision=%d raw=%s err=%v", currentRevision, currentRaw, err)
	}
}

func TestPreviewSwapReportsPreparedBatchAvailabilityWithoutConsumingPortions(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), internal.Schema(), inventory.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	owner, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	original, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: owner.ID, Name: "Beans", CanonicalYield: "2", ServingUnit: "servings", Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "200", Unit: "g"}}})
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: owner.ID, Name: "Rice"})
	if err != nil {
		t.Fatal(err)
	}
	plans := internal.NewSQLiteRepository(db, clock)
	draft := internal.Draft{Occurrences: []internal.Occurrence{{Date: "2026-10-03", SlotName: "dinner", RecipeID: original.ID, RecipeRevision: original.Revision, RecipeName: original.Name}}}
	raw, _ := json.Marshal(draft)
	if _, err := plans.Apply(ctx, owner.ID, 0, string(raw)); err != nil {
		t.Fatal(err)
	}
	inventoryRepository := inventory.NewSQLiteRepository(db).(inventory.BatchRepository)
	yield := decimalx.KnownInt(5)
	if _, err := inventoryRepository.PrepareBatch(ctx, owner.ID, "prepare-beans", "beans-batch", original.ID, original.Revision, yield, "servings", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := inventoryRepository.PrepareBatch(ctx, owner.ID, "prepare-older-beans", "older-beans-batch", original.ID, original.Revision+1, decimalx.KnownInt(2), "servings", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := inventoryRepository.ConsumeBatchPortion(ctx, owner.ID, "eat-beans", "beans-batch", decimalx.KnownInt(1), "servings", original.ID, false); err != nil {
		t.Fatal(err)
	}
	handler := NewConnectHandler(workspaces, recipes, nil, plans, nil, nil, nil, shopping.Evidence{Inventory: inventoryRepository})
	ctx = identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true})
	response, err := handler.PreviewSwap(ctx, connect.NewRequest(&planningv1.PreviewSwapRequest{WorkspaceId: owner.ID, ExpectedRevision: 1, Date: "2026-10-03", SlotName: "dinner", ReplacementRecipeId: replacement.ID}))
	if err != nil {
		t.Fatal(err)
	}
	var preview struct {
		PreparedBatchImpacts []internal.PreparedBatchImpact `json:"preparedBatchImpacts"`
	}
	if err := json.Unmarshal([]byte(response.Msg.GetPreviewJson()), &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.PreparedBatchImpacts) != 1 || preview.PreparedBatchImpacts[0].BatchID != "beans-batch" || preview.PreparedBatchImpacts[0].RecipeID != original.ID || preview.PreparedBatchImpacts[0].RecipeRevision != original.Revision || preview.PreparedBatchImpacts[0].Available != "4" || preview.PreparedBatchImpacts[0].Unit != "servings" {
		t.Fatalf("swap review must report actual available batch portions: %+v", preview.PreparedBatchImpacts)
	}
	batches, err := inventoryRepository.ListBatches(ctx, owner.ID)
	if err != nil || len(batches) != 2 || batches[0].Available.String() != "4" {
		t.Fatalf("preview must leave batch availability unchanged: %+v err=%v", batches, err)
	}
	var envelope struct {
		Draft json.RawMessage `json:"draft"`
	}
	if err := json.Unmarshal([]byte(response.Msg.GetPreviewJson()), &envelope); err != nil {
		t.Fatal(err)
	}
	if _, err := inventoryRepository.ConsumeBatchPortion(ctx, owner.ID, "eat-beans-after-review", "beans-batch", decimalx.KnownInt(1), "servings", original.ID, false); err != nil {
		t.Fatal(err)
	}
	_, err = handler.ApplyPlan(ctx, connect.NewRequest(&planningv1.ApplyPlanRequest{WorkspaceId: owner.ID, ExpectedRevision: 1, DraftJson: string(envelope.Draft)}))
	if connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("changed prepared availability must invalidate the captured batch impact: %v", err)
	}
	currentRevision, currentRaw, err := plans.Get(ctx, owner.ID)
	var current internal.Draft
	if err == nil {
		err = json.Unmarshal([]byte(currentRaw), &current)
	}
	if err != nil || currentRevision != 1 || current.Occurrences[0].RecipeID != original.ID {
		t.Fatalf("stale batch review must not apply a plan mutation: revision=%d plan=%+v err=%v", currentRevision, current, err)
	}
}

// [REQ:WEEK-007]
func TestApplyPlanRequiresLockedSlotsAndHonorsExplicitUnlock(t *testing.T) {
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
	ctx := context.Background()
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ownerWorkspace, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	soup, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Soup"})
	if err != nil {
		t.Fatal(err)
	}
	rice, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Rice"})
	if err != nil {
		t.Fatal(err)
	}
	plans := internal.NewSQLiteRepository(db, clock)
	current := internal.Draft{RunID: "locked-plan", Occurrences: []internal.Occurrence{
		{Date: "2026-10-03", SlotName: "breakfast", RecipeID: soup.ID, RecipeRevision: soup.Revision, RecipeName: soup.Name},
		{Date: "2026-10-03", SlotName: "dinner", RecipeID: soup.ID, RecipeRevision: soup.Revision, RecipeName: soup.Name, Locked: true},
	}}
	raw, _ := json.Marshal(current)
	if revision, err := plans.Apply(ctx, ownerWorkspace.ID, 0, string(raw)); err != nil || revision != 1 {
		t.Fatalf("seed revision=%d err=%v", revision, err)
	}
	handler := NewConnectHandler(workspaces, recipes, nil, plans, nil, nil, nil)
	owner := identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true})
	partial, _ := json.Marshal(internal.Draft{RunID: "partial", Occurrences: current.Occurrences[:1]})
	_, err = handler.ApplyPlan(owner, connect.NewRequest(&planningv1.ApplyPlanRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, DraftJson: string(partial)}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("omitted locked slot error=%v", err)
	}
	updated := internal.Draft{RunID: "unlock", Occurrences: []internal.Occurrence{
		current.Occurrences[0],
		{Date: "2026-10-03", SlotName: "dinner", RecipeID: rice.ID, RecipeRevision: rice.Revision, RecipeName: rice.Name, Reason: "explicitly unlocked", Locked: false},
	}}
	updatedRaw, _ := json.Marshal(updated)
	if _, err := handler.ApplyPlan(owner, connect.NewRequest(&planningv1.ApplyPlanRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, DraftJson: string(updatedRaw)})); err != nil {
		t.Fatalf("explicit unlock and replacement failed: %v", err)
	}
	_, savedRaw, err := plans.Get(ctx, ownerWorkspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	var saved internal.Draft
	if err := json.Unmarshal([]byte(savedRaw), &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Occurrences) != 2 || saved.Occurrences[1].RecipeID != rice.ID || saved.Occurrences[1].Locked {
		t.Fatalf("explicitly updated plan=%+v", saved.Occurrences)
	}
}

func TestNoochConnectRoutesWorkWithoutIdentity(t *testing.T) {
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, TestDriver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "nooch-primary.db"), MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	db.SetTestPoolInitializer(func(_ context.Context, pool *sql.DB) error {
		for _, schema := range []string{workspace.Schema(), recipe.Schema(), internal.Schema(), shopping.Schema(), feedback.Schema(), internalsupplement.Schema(), internalnutrition.Schema(), inventory.Schema(), cost.Schema()} {
			if _, err := pool.Exec(schema); err != nil {
				return err
			}
		}
		return nil
	})
	if err := db.InstallTestPool(context.Background(), filepath.Join(t.TempDir(), "nooch-auth-fixture.db"), "nooch-auth-fixture", time.Minute); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := database.WithTestMode(context.Background())
	clock := schedule.System()
	now := time.Now().UTC()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ownerWorkspace, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	original, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Beans", CanonicalYield: "2", ServingUnit: "servings", Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "200", Unit: "g"}}, Methods: []recipe.Method{{ID: "cook", PreparationMode: "ready_to_eat", Steps: []recipe.MethodStep{{ID: "step", Instruction: "Serve beans", Inputs: []string{"beans"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Rice", CanonicalYield: "2", ServingUnit: "servings", Ingredients: []recipe.Ingredient{{ID: "rice", Name: "Rice", Amount: "300", Unit: "g"}}, Methods: []recipe.Method{{ID: "cook", PreparationMode: "ready_to_eat", Steps: []recipe.MethodStep{{ID: "step", Instruction: "Serve rice", Inputs: []string{"rice"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	anchor, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Oats", CanonicalYield: "2", ServingUnit: "servings", Ingredients: []recipe.Ingredient{{ID: "oats", Name: "Oats", Amount: "100", Unit: "g"}}, Methods: []recipe.Method{{ID: "cook", PreparationMode: "ready_to_eat", Steps: []recipe.MethodStep{{ID: "step", Instruction: "Serve oats", Inputs: []string{"oats"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	repository := internal.NewSQLiteRepository(db, clock)
	shoppingRepository := shopping.NewSQLiteRepository(db, clock)
	feedbackRepository := feedback.NewSQLiteRepository(db, clock)
	inventoryRepository := inventory.NewSQLiteRepository(db)
	costRepository := cost.NewSQLiteRepository(db)
	riceStock, _ := decimalx.Parse("50")
	if err := inventoryRepository.Append(ctx, ownerWorkspace.ID, inventory.Event{ID: "rice-stock-50g", Kind: inventory.Purchase, ItemID: "rice", Amount: riceStock, Unit: "g"}); err != nil {
		t.Fatal(err)
	}
	packageAmount, _ := decimalx.Parse("200")
	packagePrice, _ := money.New(400, "USD", 2)
	if _, err := costRepository.Create(ctx, cost.Observation{ID: "rice-package-current", WorkspaceID: ownerWorkspace.ID, ItemID: "rice", PackageLabel: "200 g bag", PackageAmount: packageAmount, PackageUnit: "g", Price: packagePrice, ObservedAt: now.Add(-time.Hour), ValidThrough: now.Add(24 * time.Hour), Available: true, Source: "isolated connected fixture"}); err != nil {
		t.Fatal(err)
	}
	draft := internal.Draft{RunID: "auth-routed-read", Occurrences: []internal.Occurrence{
		{Date: "2026-10-03", SlotName: "dinner", Mode: "flexible", Quantity: "1", RecipeID: original.ID, RecipeRevision: original.Revision, RecipeName: original.Name},
		{Date: "2026-10-03", SlotName: "breakfast", Mode: "fixed", Quantity: "1", RecipeID: anchor.ID, RecipeRevision: anchor.Revision, RecipeName: anchor.Name, Locked: true},
		{Date: "2026-10-03", SlotName: "snack", Mode: "open", Quantity: "1", Reason: "owner left this slot open"},
		{Date: "2026-10-05", SlotName: "dinner", Mode: "flexible", Quantity: "1", RecipeID: replacement.ID, RecipeRevision: replacement.Revision, RecipeName: replacement.Name},
	}}
	raw, _ := json.Marshal(draft)
	if _, err := repository.Apply(ctx, ownerWorkspace.ID, 0, string(raw)); err != nil {
		t.Fatal(err)
	}
	servicePath, serviceHandler := planningconnect.NewPlanningServiceHandler(NewConnectHandler(workspaces, recipes, nil, repository, shoppingRepository, feedbackRepository, nil, shopping.Evidence{Inventory: inventoryRepository, Costs: costRepository, Now: func() time.Time { return now }}))
	supplementPath, supplementServiceHandler := supplementconnect.NewSupplementServiceHandler(supplementhandler.NewConnectHandler(internalsupplement.NewSQLiteRepository(db, clock), workspaces, nil))
	nutritionPath, nutritionServiceHandler := nutritionconnect.NewNutritionServiceHandler(nutritionhandler.NewConnectHandler(internalnutrition.NewSQLiteTargetRepository(db, clock), internalnutrition.NewSQLiteIntakeRepository(db, clock), workspaces, nil))
	workspacePath, workspaceServiceHandler := workspaceconnect.NewWorkspaceServiceHandler(workspacehandler.NewConnectHandler(workspaces, nil))
	routes := mux.NewRouter()
	routes.Handle(servicePath, serviceHandler)
	routes.PathPrefix(servicePath).Handler(serviceHandler)
	routes.Handle(supplementPath, supplementServiceHandler)
	routes.PathPrefix(supplementPath).Handler(supplementServiceHandler)
	routes.Handle(nutritionPath, nutritionServiceHandler)
	routes.PathPrefix(nutritionPath).Handler(nutritionServiceHandler)
	routes.Handle(workspacePath, workspaceServiceHandler)
	routes.PathPrefix(workspacePath).Handler(workspaceServiceHandler)
	primaryData := filepath.Join(t.TempDir(), "primary-data")
	testData := filepath.Join(t.TempDir(), "test-data")
	if err := os.MkdirAll(primaryData, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(testData, 0o700); err != nil {
		t.Fatal(err)
	}
	fileRoots := filerouting.New(storage.Paths{DataDir: primaryData})
	if err := fileRoots.InstallTestRoots(storage.Paths{DataDir: testData}, "nooch-anonymous-fixture", time.Minute); err != nil {
		t.Fatal(err)
	}
	routes.HandleFunc("/__fixture/nooch-data", func(w http.ResponseWriter, r *http.Request) {
		root, err := fileRoots.Pick(r.Context(), storage.ClassData)
		if err != nil {
			http.Error(w, "file root unavailable", http.StatusInternalServerError)
			return
		}
		if err := os.WriteFile(filepath.Join(root, "anonymous-fixture.txt"), []byte("local-fixture"), 0o600); err != nil {
			http.Error(w, "write failed", http.StatusInternalServerError)
			return
		}
		fileRoots.RecordWrite(r.Context())
		w.WriteHeader(http.StatusNoContent)
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(database.WithTestMode(r.Context())))
	}))
	defer server.Close()
	read := func() (*connect.Response[planningv1.GetPlanResponse], error) {
		client := planningconnect.NewPlanningServiceClient(server.Client(), server.URL)
		req := connect.NewRequest(&planningv1.GetPlanRequest{WorkspaceId: ownerWorkspace.ID, FromDate: "2026-10-03", ToDate: "2026-10-03"})
		return client.GetPlan(ctx, req)
	}
	got, err := read()
	if err != nil || !got.Msg.GetHasPlan() || got.Msg.GetCurrentRevision() != 1 {
		t.Fatalf("anonymous owner-workspace route: response=%v err=%v", got, err)
	}
	workspaceClient := workspaceconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	workspaceList, err := workspaceClient.ListWorkspaces(ctx, connect.NewRequest(&workspacev1.ListWorkspacesRequest{}))
	if err != nil || len(workspaceList.Msg.GetWorkspaces()) != 1 || workspaceList.Msg.GetWorkspaces()[0].GetOwnerSubject() != workspace.LocalOwnerSubject {
		t.Fatalf("anonymous workspace Connect ingress response=%v err=%v", workspaceList, err)
	}
	client := planningconnect.NewPlanningServiceClient(server.Client(), server.URL)
	supplementClient := supplementconnect.NewSupplementServiceClient(server.Client(), server.URL)
	nutritionClient := nutritionconnect.NewNutritionServiceClient(server.Client(), server.URL)
	scheduleCreate := connect.NewRequest(&supplementv1.CreateScheduleRequest{WorkspaceId: ownerWorkspace.ID, ProductRevisionId: "vitamin-d@revision-2", Dose: "1000", DoseUnit: "IU", Weekdays: []int32{1, 3, 5}, StartDate: "2026-10-01", EndDate: "2026-12-31", Confirmed: true})
	createdSchedule, err := supplementClient.CreateSchedule(ctx, scheduleCreate)
	if err != nil {
		t.Fatalf("anonymous fixed schedule creation: %v", err)
	}
	targetRequest := connect.NewRequest(&nutritionv1.CreateTargetRequest{WorkspaceId: ownerWorkspace.ID, NutrientId: "energy_kcal", Lower: "0", Upper: "2500", Period: "local_day", Scope: "expected_day", Enforcement: "informational", Provenance: "test fixture with explicit known and unknown contributions", EffectiveFrom: now.Format(time.RFC3339Nano), Active: true})
	target, err := nutritionClient.CreateTarget(ctx, targetRequest)
	if err != nil {
		t.Fatalf("anonymous nutrition target creation: %v", err)
	}
	intakeRequest := connect.NewRequest(&nutritionv1.RecordIntakeRequest{WorkspaceId: ownerWorkspace.ID, Id: "intake-dinner-energy", Date: "2026-10-03", RecipeId: original.ID, RecipeRevision: original.Revision, NutrientId: "energy_kcal", Amount: "220", Unit: "kcal", Reason: "recorded dinner"})
	if recorded, err := nutritionClient.RecordIntake(ctx, intakeRequest); err != nil || recorded.Msg.GetEvent().GetAmount() != "220" {
		t.Fatalf("anonymous intake record: response=%v err=%v", recorded, err)
	}
	intakesRequest := connect.NewRequest(&nutritionv1.ListIntakesRequest{WorkspaceId: ownerWorkspace.ID})
	intakeLog, err := nutritionClient.ListIntakes(ctx, intakesRequest)
	if err != nil || len(intakeLog.Msg.GetEvents()) != 1 || intakeLog.Msg.GetEvents()[0].GetId() != "intake-dinner-energy" {
		t.Fatalf("persisted intake log: response=%v err=%v", intakeLog, err)
	}
	evaluate := func(scope string, values []*nutritionv1.Intake) *nutritionv1.EvaluateScopeResponse {
		t.Helper()
		request := connect.NewRequest(&nutritionv1.EvaluateScopeRequest{WorkspaceId: ownerWorkspace.ID, TargetId: target.Msg.GetTarget().GetId(), TargetRevision: target.Msg.GetTarget().GetRevision(), NutrientId: "energy_kcal", Scope: scope, Intakes: values})
		response, evalErr := nutritionClient.EvaluateScope(ctx, request)
		if evalErr != nil {
			t.Fatalf("anonymous %s nutrition evaluation: %v", scope, evalErr)
		}
		return response.Msg
	}
	dayFacts := []*nutritionv1.Intake{{Date: "2026-10-03", NutrientId: "energy_kcal", Planned: "300"}, {Date: "2026-10-03", NutrientId: "energy_kcal", Planned: "500", Actual: "220", Recorded: true}, {Date: "2026-10-03", NutrientId: "energy_kcal", Past: false}}
	dayEvaluation := evaluate("expected_day", dayFacts)
	if dayEvaluation.GetKnown() != "520" || dayEvaluation.GetComplete() || len(dayEvaluation.GetUnresolved()) != 1 {
		t.Fatalf("expected-day arithmetic must replace recorded dinner plan once and preserve unknown snack: %+v", dayEvaluation)
	}
	mealEvaluation := evaluate("selected_meal", dayFacts[1:2])
	if mealEvaluation.GetKnown() != "500" || !mealEvaluation.GetComplete() {
		t.Fatalf("selected meal planned scope=%+v", mealEvaluation)
	}
	recordedEvaluation := evaluate("recorded_so_far", dayFacts[1:2])
	if recordedEvaluation.GetKnown() != "220" || !recordedEvaluation.GetComplete() {
		t.Fatalf("recorded intake scope=%+v", recordedEvaluation)
	}
	generatedRequest := connect.NewRequest(&planningv1.GeneratePlanRequest{WorkspaceId: ownerWorkspace.ID, Dates: []string{"2026-10-03"}, MealSlots: []*planningv1.MealSlot{
		{Date: "2026-10-03", SlotName: "breakfast", Mode: "fixed", Quantity: "1", LockedRecipeId: anchor.ID},
		{Date: "2026-10-03", SlotName: "dinner", Mode: "flexible", Quantity: "1"},
		{Date: "2026-10-03", SlotName: "snack", Mode: "open", Quantity: "1"},
	}})
	generated, err := client.GeneratePlan(ctx, generatedRequest)
	if err != nil {
		t.Fatalf("anonymous plan draft: %v", err)
	}
	var generatedDraft internal.Draft
	if err := json.Unmarshal([]byte(generated.Msg.GetDraftJson()), &generatedDraft); err != nil {
		t.Fatal(err)
	}
	if len(generatedDraft.Occurrences) != 3 || !generatedDraft.Occurrences[0].Locked || generatedDraft.Occurrences[0].RecipeID != anchor.ID || generatedDraft.Occurrences[2].Mode != "open" || generatedDraft.Occurrences[2].RecipeID != "" {
		t.Fatalf("generated draft lost lock/open slot identity: %+v", generatedDraft.Occurrences)
	}
	if stillSaved, err := read(); err != nil || stillSaved.Msg.GetCurrentRevision() != 1 {
		t.Fatalf("draft generation must leave the saved revision unchanged: response=%v err=%v", stillSaved, err)
	}
	feedbackRequest := connect.NewRequest(&planningv1.RecordFeedbackRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, Date: "2026-10-03", RecipeId: original.ID, Portion: "one serving", Minutes: 28})
	if recorded, err := client.RecordFeedback(ctx, feedbackRequest); err != nil || recorded.Msg.GetRecipeId() != original.ID {
		t.Fatalf("anonymous feedback record: response=%v err=%v", recorded, err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		request := connect.NewRequest(&planningv1.SetShoppingCheckedRequest{WorkspaceId: ownerWorkspace.ID, LineKey: "ingredient:beans", Checked: true})
		if response, err := client.SetShoppingChecked(ctx, request); err != nil || !response.Msg.GetChecked() {
			t.Fatalf("anonymous checklist retry %d: response=%v err=%v", attempt+1, response, err)
		}
	}
	checked, err := shoppingRepository.Checked(ctx, ownerWorkspace.ID)
	if err != nil || !checked["ingredient:beans"] {
		t.Fatalf("repeated checklist mutation must converge to one checked fact: checked=%v err=%v", checked, err)
	}
	// A checked row is only a picked-up checklist fact. It must not append
	// stock, purchase, preparation, batch-portion, or meal-intake evidence.
	shoppingEventsAfterCheck, err := inventoryRepository.List(ctx, ownerWorkspace.ID)
	if err != nil || len(shoppingEventsAfterCheck) != 1 || shoppingEventsAfterCheck[0].ID != "rice-stock-50g" || shoppingEventsAfterCheck[0].Kind != inventory.Purchase {
		t.Fatalf("checking a shopping row must leave the routed inventory ledger unchanged: events=%+v err=%v", shoppingEventsAfterCheck, err)
	}
	haveRequest := connect.NewRequest(&planningv1.SetShoppingHaveThisRequest{WorkspaceId: ownerWorkspace.ID, LineKey: "ingredient:beans", HaveThis: true})
	if have, err := client.SetShoppingHaveThis(ctx, haveRequest); err != nil || !have.Msg.GetHaveThis() {
		t.Fatalf("qualitative Have-this assertion: response=%v err=%v", have, err)
	}
	actual, _ := decimalx.Parse("25")
	for attempt := 0; attempt < 2; attempt++ {
		confirmRequest := connect.NewRequest(&planningv1.ConfirmShoppingPurchasesRequest{WorkspaceId: ownerWorkspace.ID, ReviewId: "trip-review-1", Lines: []*planningv1.ShoppingPurchaseActual{{LineKey: "ingredient:rice", ItemId: "rice", Amount: "25", Unit: "g", Price: "0.75"}, {LineKey: "ingredient:beans", ItemId: "beans", Unit: "g", Omitted: true}}})
		if confirmed, err := client.ConfirmShoppingPurchases(ctx, confirmRequest); err != nil || !confirmed.Msg.GetConfirmed() {
			t.Fatalf("actual purchase retry %d: response=%v err=%v", attempt+1, confirmed, err)
		}
	}
	if events, err := inventoryRepository.List(ctx, ownerWorkspace.ID); err != nil || len(events) != 2 || events[1].Amount.String() != actual.String() || events[1].Kind != inventory.Purchase {
		t.Fatalf("confirmed partial purchase must append once: events=%+v err=%v", events, err)
	}
	checkedPreviewRequest := connect.NewRequest(&planningv1.GetShoppingPreviewRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1})
	checkedPreview, err := client.GetShoppingPreview(ctx, checkedPreviewRequest)
	if err != nil {
		t.Fatalf("anonymous shopping reload after picked-up check: %v", err)
	}
	foundChecked := false
	for _, line := range checkedPreview.Msg.GetLines() {
		if line.GetKey() == "ingredient:beans" {
			foundChecked = line.GetChecked() && line.GetHaveThis() && line.GetNeed() == "100 g" && line.GetStock() == "unknown"
		}
		if line.GetKey() == "ingredient:rice" && (line.GetStock() != "75 g" || line.GetMissing() != "75 g") {
			t.Fatalf("actual partial purchase must reduce remaining need: line=%+v", line)
		}
	}
	if !foundChecked {
		t.Fatalf("picked-up check must persist without inventing stock or reducing remaining need: %+v", checkedPreview.Msg.GetLines())
	}
	swapRequest := connect.NewRequest(&planningv1.PreviewSwapRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, Date: "2026-10-03", SlotName: "dinner", ReplacementRecipeId: replacement.ID})
	swap, err := client.PreviewSwap(ctx, swapRequest)
	if err != nil {
		t.Fatalf("anonymous connected swap preview: %v", err)
	}
	var swapPreview struct {
		ShoppingChanges []shopping.Change
	}
	if err := json.Unmarshal([]byte(swap.Msg.GetPreviewJson()), &swapPreview); err != nil {
		t.Fatal(err)
	}
	if len(swapPreview.ShoppingChanges) != 2 || swapPreview.ShoppingChanges[0].Key != "ingredient:beans" || swapPreview.ShoppingChanges[0].Before == nil || swapPreview.ShoppingChanges[1].Key != "ingredient:rice" || swapPreview.ShoppingChanges[1].Before == nil || swapPreview.ShoppingChanges[1].After == nil {
		t.Fatalf("connected swap shopping impact=%+v", swapPreview.ShoppingChanges)
	}
	riceImpact := swapPreview.ShoppingChanges[1].After
	if swapPreview.ShoppingChanges[1].Before.Need != "150 g" || riceImpact.Need != "300 g" || riceImpact.Stock != "75 g" || riceImpact.Missing != "225 g" || riceImpact.PackageCount != "2" || riceImpact.Price != "4.00 USD / 200 g" || riceImpact.PortionCost != "6 USD" || riceImpact.CheckoutTotal != "8 USD" || riceImpact.ActualSpend != "unknown" {
		t.Fatalf("anonymous swap must expose package-aware stock and price impacts without claiming spend: %+v", riceImpact)
	}
	encodedRiceImpact, err := json.Marshal(riceImpact)
	if err != nil {
		t.Fatal(err)
	}
	var riceImpactJSON map[string]any
	if err := json.Unmarshal(encodedRiceImpact, &riceImpactJSON); err != nil {
		t.Fatal(err)
	}
	if riceImpactJSON["label"] != "Rice" || riceImpactJSON["need"] != "300 g" || riceImpactJSON["stock"] != "75 g" || riceImpactJSON["missing"] != "225 g" || riceImpactJSON["packageCount"] != "2" || riceImpactJSON["price"] != "4.00 USD / 200 g" || riceImpactJSON["portionCost"] != "6 USD" || riceImpactJSON["checkoutTotal"] != "8 USD" || riceImpactJSON["actualSpend"] != "unknown" {
		t.Fatalf("anonymous shopping impact JSON must use the UI's camelCase fields: %s", encodedRiceImpact)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(swap.Msg.GetPreviewJson()), &envelope); err != nil {
		t.Fatal(err)
	}
	applyRequest := connect.NewRequest(&planningv1.ApplyPlanRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, DraftJson: string(envelope["draft"])})
	stockIncrease, _ := decimalx.Parse("10")
	if err := inventoryRepository.Append(ctx, ownerWorkspace.ID, inventory.Event{ID: "rice-stock-added-after-review", Kind: inventory.Correction, ItemID: "rice", Amount: stockIncrease, Unit: "g"}); err != nil {
		t.Fatal(err)
	}
	newPackagePrice, _ := money.New(300, "USD", 2)
	if _, err := costRepository.Create(ctx, cost.Observation{ID: "rice-package-better-after-review", WorkspaceID: ownerWorkspace.ID, ItemID: "rice", PackageLabel: "200 g bag", PackageAmount: packageAmount, PackageUnit: "g", Price: newPackagePrice, ObservedAt: now, ValidThrough: now.Add(24 * time.Hour), Available: true, Source: "isolated updated connected fixture"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ApplyPlan(ctx, applyRequest); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("changed stock and price must invalidate the captured shopping review: %v", err)
	}
	unchangedRevision, unchangedRaw, err := repository.Get(ctx, ownerWorkspace.ID)
	var unchanged internal.Draft
	if err == nil {
		err = json.Unmarshal([]byte(unchangedRaw), &unchanged)
	}
	unchangedDinner := ""
	for _, occurrence := range unchanged.Occurrences {
		if occurrence.Date == "2026-10-03" && occurrence.SlotName == "dinner" {
			unchangedDinner = occurrence.RecipeID
		}
	}
	if err != nil || unchangedRevision != 1 || unchangedDinner != original.ID {
		t.Fatalf("stale shopping review must not apply a plan mutation: revision=%d plan=%+v err=%v", unchangedRevision, unchanged, err)
	}
	swapRequest = connect.NewRequest(&planningv1.PreviewSwapRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, Date: "2026-10-03", SlotName: "dinner", ReplacementRecipeId: replacement.ID})
	swap, err = client.PreviewSwap(ctx, swapRequest)
	if err != nil {
		t.Fatalf("refresh current shopping preview: %v", err)
	}
	if err := json.Unmarshal([]byte(swap.Msg.GetPreviewJson()), &swapPreview); err != nil {
		t.Fatal(err)
	}
	riceImpact = swapPreview.ShoppingChanges[1].After
	if riceImpact.Stock != "85 g" || riceImpact.Missing != "215 g" || riceImpact.Price != "3.00 USD / 200 g" || riceImpact.PortionCost != "4.5 USD" || riceImpact.CheckoutTotal != "6 USD" {
		t.Fatalf("refreshed shopping impact did not use current stock and price: %+v", riceImpact)
	}
	if err := json.Unmarshal([]byte(swap.Msg.GetPreviewJson()), &envelope); err != nil {
		t.Fatal(err)
	}
	applyRequest = connect.NewRequest(&planningv1.ApplyPlanRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, DraftJson: string(envelope["draft"])})
	applied, err := client.ApplyPlan(ctx, applyRequest)
	if err != nil || applied.Msg.GetRevision() != 2 {
		t.Fatalf("anonymous apply of reviewed swap: response=%v err=%v", applied, err)
	}
	beforeRetryRevision, beforeRetryRaw, err := repository.Get(ctx, ownerWorkspace.ID)
	if err != nil || beforeRetryRevision != 2 {
		t.Fatalf("read plan before lost-response retry: revision=%d err=%v", beforeRetryRevision, err)
	}
	var beforeRetry internal.Draft
	if err := json.Unmarshal([]byte(beforeRetryRaw), &beforeRetry); err != nil {
		t.Fatal(err)
	}
	// Model a lost first response: replay the identical workspace, expected
	// revision, and payload through Connect and require the original receipt.
	retried, err := client.ApplyPlan(ctx, applyRequest)
	if err != nil || retried.Msg.GetRevision() != applied.Msg.GetRevision() || retried.Msg.GetPlanJson() != applied.Msg.GetPlanJson() {
		t.Fatalf("identical committed retry: response=%v err=%v", retried, err)
	}
	retryReadback, err := client.GetPlan(ctx, connect.NewRequest(&planningv1.GetPlanRequest{WorkspaceId: ownerWorkspace.ID, FromDate: "2026-10-03", ToDate: "2026-10-05"}))
	if err != nil || retryReadback.Msg.GetCurrentRevision() != 2 {
		t.Fatalf("retry readback revision=%v err=%v", retryReadback, err)
	}
	var retryDraft internal.Draft
	if err := json.Unmarshal([]byte(retryReadback.Msg.GetDraftJson()), &retryDraft); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(retryDraft.Occurrences, beforeRetry.Occurrences) {
		t.Fatalf("retry changed persisted occurrence identities: before=%+v after=%+v", beforeRetry.Occurrences, retryDraft.Occurrences)
	}
	schedulesRequest := connect.NewRequest(&supplementv1.ListSchedulesRequest{WorkspaceId: ownerWorkspace.ID})
	schedules, err := supplementClient.ListSchedules(ctx, schedulesRequest)
	if err != nil || len(schedules.Msg.GetSchedules()) != 1 || schedules.Msg.GetSchedules()[0].GetDose() != createdSchedule.Msg.GetSchedule().GetDose() || schedules.Msg.GetSchedules()[0].GetRevision() != createdSchedule.Msg.GetSchedule().GetRevision() {
		t.Fatalf("plan change must not adjust fixed supplement schedule: schedules=%v err=%v", schedules, err)
	}
	staleApply := connect.NewRequest(&planningv1.ApplyPlanRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, DraftJson: string(raw)})
	if _, err := client.ApplyPlan(ctx, staleApply); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("anonymous stale plan write error=%v, want aborted", err)
	}
	reloadRequest := connect.NewRequest(&planningv1.GetPlanRequest{WorkspaceId: ownerWorkspace.ID, FromDate: "2026-10-03", ToDate: "2026-10-03"})
	reloaded, err := client.GetPlan(ctx, reloadRequest)
	if err != nil {
		t.Fatal(err)
	}
	var persisted internal.Draft
	if err := json.Unmarshal([]byte(reloaded.Msg.GetDraftJson()), &persisted); err != nil {
		t.Fatal(err)
	}
	if reloaded.Msg.GetCurrentRevision() != 2 || len(persisted.Occurrences) != 3 {
		t.Fatalf("reloaded persisted swap=%+v revision=%d", persisted, reloaded.Msg.GetCurrentRevision())
	}
	history, err := feedbackRepository.Get(ctx, ownerWorkspace.ID, "2026-10-03")
	if err != nil || history.RecipeID != original.ID || history.Portion != "one serving" || history.Minutes != 28 {
		t.Fatalf("plan apply must preserve recorded meal history: history=%+v err=%v", history, err)
	}
	bySlot := map[string]internal.Occurrence{}
	for _, occurrence := range persisted.Occurrences {
		bySlot[occurrence.SlotName] = occurrence
	}
	if bySlot["dinner"].RecipeID != replacement.ID || !bySlot["breakfast"].Locked || bySlot["breakfast"].RecipeID != anchor.ID || bySlot["snack"].Mode != "open" || bySlot["snack"].RecipeID != "" {
		t.Fatalf("swap lost locked anchor or open slot: %+v", persisted.Occurrences)
	}
	weekRequest := connect.NewRequest(&planningv1.GetPlanRequest{WorkspaceId: ownerWorkspace.ID, FromDate: "2026-10-03", ToDate: "2026-10-09"})
	weekPlan, err := client.GetPlan(ctx, weekRequest)
	if err != nil {
		t.Fatal(err)
	}
	var weekDraft internal.Draft
	if err := json.Unmarshal([]byte(weekPlan.Msg.GetDraftJson()), &weekDraft); err != nil {
		t.Fatal(err)
	}
	if len(weekDraft.Occurrences) != 4 || weekPlan.Msg.GetCurrentRevision() != reloaded.Msg.GetCurrentRevision() || !reflect.DeepEqual(weekDraft.Occurrences[:len(persisted.Occurrences)], persisted.Occurrences) || weekDraft.Occurrences[3].Date != "2026-10-05" || weekDraft.Occurrences[3].RecipeID != replacement.ID {
		t.Fatalf("Today and Week range reads diverged: today=%+v week=%+v", persisted.Occurrences, weekDraft.Occurrences)
	}
	shoppingRequest := connect.NewRequest(&planningv1.GetShoppingPreviewRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 2})
	shoppingPreview, err := client.GetShoppingPreview(ctx, shoppingRequest)
	if err != nil {
		t.Fatal(err)
	}
	if len(shoppingPreview.Msg.GetLines()) != 2 || shoppingPreview.Msg.GetLines()[0].GetKey() != "ingredient:oats" || shoppingPreview.Msg.GetLines()[0].GetStock() != "unknown" || shoppingPreview.Msg.GetLines()[0].GetPrice() != "unknown" || shoppingPreview.Msg.GetLines()[1].GetKey() != "ingredient:rice" || shoppingPreview.Msg.GetLines()[1].GetNeed() != "300 g" || shoppingPreview.Msg.GetLines()[1].GetStock() != "85 g" || shoppingPreview.Msg.GetLines()[1].GetMissing() != "215 g" || shoppingPreview.Msg.GetLines()[1].GetPackageCount() != "2" || shoppingPreview.Msg.GetLines()[1].GetPortionCost() != "4.5 USD" || shoppingPreview.Msg.GetLines()[1].GetCheckoutTotal() != "6 USD" || shoppingPreview.Msg.GetLines()[1].GetActualSpend() != "unknown" {
		t.Fatalf("persisted shopping preview=%+v", shoppingPreview.Msg.GetLines())
	}
	targetWeekRequest := connect.NewRequest(&planningv1.GetShoppingPreviewRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 2, FromDate: "2026-10-05", ToDate: "2026-10-05"})
	targetWeek, err := client.GetShoppingPreview(ctx, targetWeekRequest)
	if err != nil || len(targetWeek.Msg.GetLines()) != 1 || targetWeek.Msg.GetLines()[0].GetSourceRecipeIds()[0] != replacement.ID || targetWeek.Msg.GetLines()[0].GetNeed() != "150 g" {
		t.Fatalf("target-week grocery preview must contain only target-date demand and provenance: response=%v err=%v", targetWeek, err)
	}
	partialRange, err := client.GetShoppingPreview(ctx, connect.NewRequest(&planningv1.GetShoppingPreviewRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 2, FromDate: "2026-10-05"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument || partialRange != nil {
		t.Fatalf("partial grocery date range must be rejected: response=%v err=%v", partialRange, err)
	}
	badRange, err := client.GetShoppingPreview(ctx, connect.NewRequest(&planningv1.GetShoppingPreviewRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 2, FromDate: "2026-10-06", ToDate: "2026-10-05"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument || badRange != nil {
		t.Fatalf("reversed grocery date range must be rejected: response=%v err=%v", badRange, err)
	}
	staleScoped, err := client.GetShoppingPreview(ctx, connect.NewRequest(&planningv1.GetShoppingPreviewRequest{WorkspaceId: ownerWorkspace.ID, ExpectedRevision: 1, FromDate: "2026-10-05", ToDate: "2026-10-05"}))
	if connect.CodeOf(err) != connect.CodeAborted || staleScoped != nil {
		t.Fatalf("scoped grocery preview must preserve revision conflict semantics: response=%v err=%v", staleScoped, err)
	}
	stockAfterPlan, err := inventoryRepository.List(ctx, ownerWorkspace.ID)
	stockTotal := decimalx.KnownInt(0)
	for _, event := range stockAfterPlan {
		stockTotal, _ = decimalx.Add(stockTotal, event.Amount)
	}
	if err != nil || len(stockAfterPlan) != 3 || stockTotal.String() != "85" {
		t.Fatalf("planned future and current portions must not reserve or consume stock: events=%+v err=%v", stockAfterPlan, err)
	}
	receipt := targetWeek.Msg.GetLatestPurchaseReview()
	if receipt.GetReviewId() != "trip-review-1" || !receipt.GetRecoveryAvailable() || len(receipt.GetLines()) != 2 || !receipt.GetLines()[0].GetOmitted() {
		t.Fatalf("selected-week demand excluded a row but the receipt must retain its complete review: %v", receipt)
	}
	undoPurchase := connect.NewRequest(&planningv1.RecoverShoppingPurchaseRequest{WorkspaceId: ownerWorkspace.ID, ReviewId: receipt.GetReviewId()})
	for range 2 {
		if result, err := client.RecoverShoppingPurchase(ctx, undoPurchase); err != nil || !result.Msg.GetRecovered() {
			t.Fatalf("routed purchase reversal and identical retry: response=%v err=%v", result, err)
		}
	}
	afterUndo, err := client.GetShoppingPreview(ctx, targetWeekRequest)
	if err != nil || afterUndo.Msg.GetLatestPurchaseReview() != nil || len(afterUndo.Msg.GetLines()) != 1 ||
		afterUndo.Msg.GetLines()[0].GetStock() != "60 g" || afterUndo.Msg.GetLines()[0].GetMissing() != "90 g" {
		t.Fatalf("purchase undo must restore grocery shortage without changing the plan: response=%v err=%v", afterUndo, err)
	}
	eventsAfterUndo, err := inventoryRepository.List(ctx, ownerWorkspace.ID)
	if err != nil || len(eventsAfterUndo) != 4 || eventsAfterUndo[3].Kind != inventory.PurchaseReversal || eventsAfterUndo[3].Amount.String() != "25" {
		t.Fatalf("purchase reversal must append exactly once and preserve original events: events=%+v err=%v", eventsAfterUndo, err)
	}
	checkedAfterUndo, err := shoppingRepository.Checked(ctx, ownerWorkspace.ID)
	if err != nil || !checkedAfterUndo["ingredient:beans"] {
		t.Fatalf("purchase reversal changed a pickup check: checked=%v err=%v", checkedAfterUndo, err)
	}

	stats := db.LeaseStats()
	if stats.TestPoolRequests == 0 || stats.PrimaryDuringTestModeRequests != 0 {
		t.Fatalf("routed storage stats=%+v; anonymous route should use only the isolated test SQL pool", stats)
	}
	var primaryPlanTable int
	if err := db.Primary().QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='plan_snapshots'`).Scan(&primaryPlanTable); err != nil {
		t.Fatal(err)
	}
	if primaryPlanTable != 0 {
		t.Fatalf("test schema leaked into primary database: found %d plan tables", primaryPlanTable)
	}
	writeResp, err := server.Client().Post(server.URL+"/__fixture/nooch-data", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	writeResp.Body.Close()
	if writeResp.StatusCode != http.StatusNoContent {
		t.Fatalf("anonymous routed file write status=%d", writeResp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(primaryData, "anonymous-fixture.txt")); !os.IsNotExist(err) {
		t.Fatalf("anonymous fixture write leaked into primary file root: err=%v", err)
	}
	contents, err := os.ReadFile(filepath.Join(testData, "anonymous-fixture.txt"))
	if err != nil || string(contents) != "local-fixture" {
		t.Fatalf("test-root file contents=%q err=%v", contents, err)
	}
	fileStats := fileRoots.LeaseStats()
	if fileStats.TestRootWrites != 1 || fileStats.PrimaryWritesDuringTestMode != 0 {
		t.Fatalf("anonymous routed file stats=%+v", fileStats)
	}
}

// [REQ:EXPL-002]
func TestExploreRecipesUsesSharedEligibilityAndReturnsOnlyEligibleWorkspaceRecipes(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), recipe.Schema(), profile.Schema(), internal.Schema(), cost.Schema(), inventory.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ownerWorkspace, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	reheatMinutes := int32(3)
	allowed, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Bean soup", Notes: "A saved recipe", CanonicalYield: "2", ServingUnit: "bowls", Groups: []string{"beans"}, AllergenEvidence: map[string]string{"peanut": "declared-absent-within-scope", "soy": "declared-absent-within-scope"}, Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "100", Unit: "g"}}, Methods: []recipe.Method{{ID: "assemble", Name: "Assemble", PreparationMode: "assembly", Batchable: true, ReheatMinutes: &reheatMinutes, MaxBatchServings: "4", Steps: []recipe.MethodStep{{ID: "serve", Inputs: []string{"beans"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	addition, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Bean rice bowl", CanonicalYield: "2", ServingUnit: "bowls", Groups: []string{"beans"}, AllergenEvidence: map[string]string{"peanut": "declared-absent-within-scope", "soy": "declared-absent-within-scope"}, Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "100", Unit: "g"}, {ID: "rice", Name: "Rice", Amount: "100", Unit: "g"}}, Methods: []recipe.Method{{ID: "assemble", Name: "Assemble", PreparationMode: "assembly", Steps: []recipe.MethodStep{{ID: "serve", Inputs: []string{"beans", "rice"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Excluded meal", Groups: []string{"meat"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Unknown allergen meal", Groups: []string{"beans"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = recipes.Create(ctx, recipe.CreateInput{WorkspaceID: ownerWorkspace.ID, Name: "Soy meal", Groups: []string{"soy"}, AllergenEvidence: map[string]string{"soy": "declared-present"}, Methods: []recipe.Method{{ID: "assemble", Name: "Assemble", PreparationMode: "assembly"}}})
	if err != nil {
		t.Fatal(err)
	}
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	if _, err := profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: ownerWorkspace.ID, ExcludedGroups: []string{"meat"}, Allergies: []string{"soy", "Peanuts"}, Appliances: []string{"stove"}, CostWeight: 1, VarietyWeight: 1, KitchenDevices: []profile.KitchenDevice{{ID: "range", Type: "range", Count: 1, Capacity: "4 burners", Capabilities: []string{"cooktop"}}}}); err != nil {
		t.Fatal(err)
	}
	savedProfile, err := profiles.Get(ctx, ownerWorkspace.ID)
	if err != nil || savedProfile.CostWeight <= 0 {
		t.Fatalf("cost preference was not retained: profile=%+v err=%v", savedProfile, err)
	}
	plans := internal.NewSQLiteRepository(db, clock)
	today := clock.Now().Format(time.DateOnly)
	planned := internal.Draft{Occurrences: []internal.Occurrence{{Date: today, SlotName: "dinner", Quantity: "1", RecipeID: allowed.ID, RecipeRevision: allowed.Revision, RecipeName: allowed.Name, Reason: "Pinned test plan"}}}
	plannedJSON, err := json.Marshal(planned)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plans.Apply(ctx, ownerWorkspace.ID, 0, string(plannedJSON)); err != nil {
		t.Fatal(err)
	}
	now := clock.Now()
	priceRepo := cost.NewSQLiteRepository(db)
	packageAmount := decimalx.KnownInt(100)
	packagePrice, err := money.New(250, "USD", 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, itemID := range []string{"beans", "rice"} {
		if _, err := priceRepo.Create(ctx, cost.Observation{ID: itemID + "-offer", WorkspaceID: ownerWorkspace.ID, ItemID: itemID, PackageAmount: packageAmount, PackageUnit: "g", Price: packagePrice, ObservedAt: now.Add(-time.Hour), ValidThrough: now.Add(24 * time.Hour), Available: true, Source: "current test offer"}); err != nil {
			t.Fatal(err)
		}
	}
	stockRepo := inventory.NewSQLiteRepository(db)
	if err := stockRepo.Append(ctx, ownerWorkspace.ID, inventory.Event{ID: "beans-stock", Kind: inventory.Assertion, ItemID: "beans", Amount: decimalx.KnownInt(50), Unit: "g", AmountMode: inventory.AmountExact, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	handler := NewConnectHandler(workspaces, recipes, profiles, plans, nil, nil, nil, shopping.Evidence{Inventory: stockRepo, Costs: priceRepo, Now: clock.Now})
	request := connect.NewRequest(&planningv1.ExploreRecipesRequest{WorkspaceId: ownerWorkspace.ID, RecommendationDate: today})
	response, err := handler.ExploreRecipes(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if !response.Msg.ProfileConfigured || response.Msg.ProfileRevision == 0 || response.Msg.PlanRevision != 1 || response.Msg.SavedRecipeCount != 5 || len(response.Msg.Candidates) != 2 || len(response.Msg.StarterCandidates) < 3 || len(response.Msg.BlockingReasons) < 4 {
		t.Fatalf("response=%+v", response.Msg)
	}
	starterKeys := make(map[string]string, len(response.Msg.StarterCandidates))
	for _, candidate := range response.Msg.StarterCandidates {
		if candidate.CuratedSource != nil {
			starterKeys[candidate.Name] = candidate.CuratedSource.Key
		}
	}
	for name, key := range map[string]string{"Black bean sweet potato hash": "black-bean-sweet-potato-hash", "Tomato spinach chickpeas over quinoa": "tomato-spinach-chickpeas-over-quinoa", "Lemon lentil quinoa salad": "lemon-lentil-quinoa-salad", "Lemon lentil rice pilaf": "lemon-lentil-rice-pilaf", "Tomato carrot lentil stew": "tomato-carrot-lentil-stew"} {
		if starterKeys[name] != key {
			t.Fatalf("soy-absent vegan starter %q should remain discoverable under the active soy restriction: key=%q candidates=%+v", name, starterKeys[name], response.Msg.StarterCandidates)
		}
	}
	var got, affordableCandidate *planningv1.ExploreRecipeCandidate
	for _, candidate := range response.Msg.Candidates {
		if candidate.RecipeId == allowed.ID {
			got = candidate
		}
		if candidate.RecipeId == addition.ID {
			affordableCandidate = candidate
		}
	}
	if got == nil || affordableCandidate == nil {
		t.Fatalf("expected both saved eligible recipes: %+v", response.Msg.Candidates)
	}
	if got.RecipeId != allowed.ID || got.RecipeRevision != allowed.Revision || got.Summary != "A saved recipe" || len(got.MethodAssessments) != 1 || got.MethodAssessments[0].MethodId != "assemble" || got.MethodAssessments[0].Status != "eligible" {
		t.Fatalf("candidate=%+v", got)
	}
	fitByCode := make(map[string]*planningv1.ExploreFitReason, len(got.FitReasons))
	for _, reason := range got.FitReasons {
		fitByCode[reason.Code] = reason
	}
	if fitByCode["excluded_groups_clear"] == nil || fitByCode["allergen_declared_absent"] == nil || fitByCode["method_viable"] == nil {
		t.Fatalf("fit reasons are not grounded in evaluated profile and recipe facts: %+v", got.FitReasons)
	}
	if stockReason := fitByCode["uses_kitchen_stock"]; stockReason == nil || stockReason.Rule != "Beans" || stockReason.Reference != "kitchen.exact_positive_stock" || !strings.Contains(stockReason.Message, "compare recipe quantities") {
		t.Fatalf("stock-based discovery must cite known positive Kitchen evidence without claiming sufficiency: %+v", got.FitReasons)
	}
	if batchReason := fitByCode["batch_reuse_supported"]; batchReason == nil || batchReason.MethodId != "assemble" || !strings.Contains(batchReason.Message, "2 servings") {
		t.Fatalf("batch reuse suggestion must be grounded in an eligible method, servings, and reheat evidence: %+v", got.FitReasons)
	}
	for _, reason := range got.FitReasons {
		if reason.Code == "different_from_current_week" {
			t.Fatalf("a recipe already on this week's plan must not be called different: %+v", got.FitReasons)
		}
	}
	differentSuggestionFound := false
	for _, candidate := range response.Msg.StarterCandidates {
		for _, reason := range candidate.FitReasons {
			if reason.Code == "different_from_current_week" {
				differentSuggestionFound = true
				if reason.Reference != "plan.current_week.recipe_ids" {
					t.Fatalf("variety recommendation needs a current-week plan reference: %+v", reason)
				}
			}
		}
	}
	if !differentSuggestionFound {
		t.Fatalf("eligible starter meals absent from the current plan should be surfaced for variety: %+v", response.Msg.StarterCandidates)
	}
	var affordableReason *planningv1.ExploreFitReason
	for _, reason := range affordableCandidate.FitReasons {
		if reason.Code == "affordable_addition" {
			affordableReason = reason
		}
	}
	if affordableReason == nil || !strings.Contains(affordableReason.Message, "Beans") || !strings.Contains(affordableReason.Message, "cover every recipe ingredient") {
		t.Fatalf("Explore must include modeled cost and reused current-week needs only with complete price evidence: %+v", affordableCandidate.FitReasons)
	}
	blocking := map[string]bool{}
	for _, reason := range response.Msg.BlockingReasons {
		blocking[reason.Code] = true
	}
	if !blocking["excluded_group"] || !blocking["allergen_evidence_unknown"] || !blocking["allergen_present"] || !blocking["method_missing"] {
		t.Fatalf("blocking reasons=%+v", response.Msg.BlockingReasons)
	}
	for _, candidate := range response.Msg.Candidates {
		if candidate.Name == "Excluded meal" || candidate.Name == "Soy meal" || candidate.Name == "Unknown allergen meal" {
			t.Fatalf("ineligible or unresolved saved recipe appeared in Explore: %+v", candidate)
		}
	}
}
