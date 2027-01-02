package planning

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/starter"
	"nutrition-planner/internal/workspace"
)

// The first dinner uses the starter library before anyone saves a kitchen
// profile or enters prices. Its draft must survive the same checks as any edit.
func TestStarterDinnerCanBeAppliedWithoutEditing(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "nooch.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	clock := schedule.NewFake(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	for _, schema := range []string{workspace.Schema(), catalog.Schema(), recipe.Schema(), internal.Schema(), profile.Schema(), nutrition.Schema(), inventory.Schema(), routine.Schema(), cost.Schema(), shopping.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	require.NoError(t, starter.EnsureDefault(ctx, db, clock))
	homes := workspace.NewSQLiteRepository(db, clock)
	items, err := homes.List(ctx, workspace.LocalOwnerSubject)
	require.NoError(t, err)
	require.Len(t, items, 1)
	id := items[0].ID
	plans := internal.NewSQLiteRepository(db, clock)
	h := NewConnectHandler(workspace.NewService(homes), recipe.NewService(recipe.NewSQLiteRepository(db, clock)), profile.NewService(profile.NewSQLiteRepository(db, clock)), plans, nil, nil, nil, shopping.Evidence{Now: clock.Now, Costs: cost.NewSQLiteRepository(db)})
	res, err := h.GeneratePlan(ctx, connect.NewRequest(&v1.GeneratePlanRequest{WorkspaceId: id, Seed: 17, MealSlots: []*v1.MealSlot{{Date: "2026-12-29", SlotName: "dinner", Mode: "flexible", Quantity: "2"}}}))
	require.NoError(t, err)
	_, err = h.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{WorkspaceId: id, DraftJson: res.Msg.DraftJson, ExpectedRevision: res.Msg.CurrentRevision}))
	require.NoError(t, err)
	revision, raw, err := plans.Get(ctx, id)
	require.NoError(t, err)
	require.Greater(t, revision, res.Msg.CurrentRevision)
	var saved internal.Draft
	require.NoError(t, json.Unmarshal([]byte(raw), &saved))
	require.Len(t, saved.Occurrences, 1)
	require.NotEmpty(t, saved.Occurrences[0].RecipeID)
	require.Equal(t, "2", saved.Occurrences[0].Quantity)
}
