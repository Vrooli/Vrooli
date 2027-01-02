package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

type benchmarkSavedPlan struct {
	planning.Repository
	raw string
}

func (p benchmarkSavedPlan) Get(context.Context, string) (int64, string, error) { return 1, p.raw, nil }

// BenchmarkGetPlanWeek measures the handler with a preloaded plan document and real SQLite recipe reads.
func BenchmarkGetPlanWeek(b *testing.B) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(workspace.Schema() + recipe.Schema()); err != nil {
		b.Fatal(err)
	}
	ctx := b.Context()
	clock := schedule.System()
	ws := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	home, err := ws.Create(ctx, workspace.CreateInput{Name: "Home", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		b.Fatal(err)
	}
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	draft := planning.Draft{}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, slot := range []string{"breakfast", "lunch", "dinner"} {
		item, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: home.ID, Name: slot, CanonicalYield: "1", Ingredients: []recipe.Ingredient{{ID: "beans", Name: "Beans", Amount: "100", Unit: "g"}}})
		if err != nil {
			b.Fatal(err)
		}
		draft.InputReferences = append(draft.InputReferences, fmt.Sprintf("recipe:%s:%d", item.ID, item.Revision))
		for day := 0; day < 28; day++ {
			draft.Occurrences = append(draft.Occurrences, planning.Occurrence{Date: start.AddDate(0, 0, day).Format(time.DateOnly), SlotName: slot, RecipeID: item.ID, RecipeRevision: item.Revision, Quantity: "1"})
		}
	}
	data, err := json.Marshal(draft)
	if err != nil {
		b.Fatal(err)
	}
	h := NewConnectHandler(ws, recipes, nil, benchmarkSavedPlan{raw: string(data)}, nil, nil, nil)
	req := connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: home.ID, FromDate: "2026-12-01", ToDate: "2026-12-07"})
	b.ReportAllocs()
	for b.Loop() {
		result, err := h.GetPlan(ctx, req)
		if err != nil || !result.Msg.HasPlan {
			b.Fatalf("missing plan: %v", err)
		}
	}
}

type readWorkspace struct{ workspace.Service }

func (readWorkspace) Get(context.Context, string, string) (workspace.Workspace, error) {
	return workspace.Workspace{ID: "home"}, nil
}

type countedRecipes struct {
	recipe.Service
	reads       int
	unavailable bool
}

func (r *countedRecipes) GetRevision(_ context.Context, id, ws string, revision int64) (recipe.Recipe, error) {
	r.reads++
	if r.unavailable {
		return recipe.Recipe{}, recipe.ErrNotFound{ID: id}
	}
	return recipe.Recipe{ID: id, WorkspaceID: ws, Revision: revision, Name: "Beans", CanonicalYield: "1"}, nil
}

func TestGetPlanReadsEachPinOnceAndRechecksNextRequest(t *testing.T) {
	raw, err := json.Marshal(planning.Draft{Occurrences: []planning.Occurrence{
		{Date: "2026-12-01", SlotName: "dinner", RecipeID: "r", RecipeRevision: 1, Quantity: "1"},
		{Date: "2026-12-02", SlotName: "dinner", RecipeID: "r", RecipeRevision: 1, Quantity: "1"},
	}, InputReferences: []string{"recipe:r:1", "recipe:r:2"}})
	if err != nil {
		t.Fatal(err)
	}
	recipes := &countedRecipes{}
	h := NewConnectHandler(readWorkspace{}, recipes, nil, benchmarkSavedPlan{raw: string(raw)}, nil, nil, nil)
	req := connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: "home", FromDate: "2026-12-01", ToDate: "2026-12-07"})
	if _, err := h.GetPlan(t.Context(), req); err != nil || recipes.reads != 2 {
		t.Fatalf("reads=%d, error=%v", recipes.reads, err)
	}
	recipes.unavailable = true
	if _, err := h.GetPlan(t.Context(), req); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("missing pin should invalidate plan: %v", err)
	}
}
