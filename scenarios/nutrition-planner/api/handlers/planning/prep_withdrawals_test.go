package planning

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	planningconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning/planning_v1connect"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/workspace"
)

func TestSavedPrepWithdrawalSurvivesUnrelatedEditsAndReAdd(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nooch.sqlite")
	clock := schedule.NewFake(time.Date(2026, 12, 2, 16, 0, 0, 0, time.UTC))
	open := func() (*database.RoutedDB, planningconnect.PlanningServiceClient, func()) {
		t.Helper()
		sqlite, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)")
		require.NoError(t, err)
		sqlite.SetMaxOpenConns(1)
		db := database.NewFromPrimary(sqlite)
		routes := mux.NewRouter()
		for _, schema := range []string{
			workspace.Schema(), recipe.Schema(), profile.Schema(), Schema(), catalog.Schema(),
			cost.Schema(), inventory.Schema(), nutrition.Schema(), routine.Schema(),
		} {
			_, err := db.ExecContext(ctx, schema)
			require.NoError(t, err)
		}
		Module(db, clock, log.Default()).Mount(routes)
		server := httptest.NewServer(routes)
		return db, planningconnect.NewPlanningServiceClient(server.Client(), server.URL), sync.OnceFunc(func() {
			server.Close()
			require.NoError(t, db.Close())
		})
	}
	db, client, closeFirst := open()
	t.Cleanup(closeFirst)
	owner, err := workspace.NewSQLiteRepository(db, clock).Create(ctx, workspace.Workspace{
		Name: "Nooch handoff", OwnerSubject: workspace.LocalOwnerSubject,
	})
	require.NoError(t, err)
	profiles := profile.NewService(profile.NewSQLiteRepository(db, clock))
	initialKitchen, err := profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: owner.ID, Appliances: []string{"stove"}})
	require.NoError(t, err)
	recipes := recipe.NewService(recipe.NewSQLiteRepository(db, clock))
	active, passive := int32(8), int32(20)
	cooking, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: owner.ID, Name: "Cooked oats", CanonicalYield: "2",
		Methods: []recipe.Method{{ID: "cook", Name: "Cook", PreparationMode: "cooking", RequiredAppliances: []string{"stove"},
			Batchable: true, MaxBatchServings: "4", ReheatMinutes: &active,
			Steps: []recipe.MethodStep{{ID: "mix", Instruction: "Stir oats", ActiveMinutes: &active, PassiveMinutes: &passive}},
		}},
	})
	require.NoError(t, err)
	untimed, err := recipes.Create(ctx, recipe.CreateInput{WorkspaceID: owner.ID, Name: "Prepared oats", CanonicalYield: "2"})
	require.NoError(t, err)
	const date, unrelatedDate = "2026-12-04", "2026-12-06"
	meal := internal.Occurrence{Date: date, SlotName: "dinner", Mode: "flexible", Quantity: "2",
		RecipeID: cooking.ID, RecipeRevision: cooking.Revision, RecipeName: cooking.Name}
	gap := internal.Unresolved{Date: date, SlotName: "dinner", Code: "unassigned", Message: "Choose a meal"}
	apply := func(expected int64, draft internal.Draft) int64 {
		t.Helper()
		raw, err := json.Marshal(draft)
		require.NoError(t, err)
		reply, err := client.ApplyPlan(ctx, connect.NewRequest(&v1.ApplyPlanRequest{
			WorkspaceId: owner.ID, ExpectedRevision: expected, DraftJson: string(raw),
		}))
		require.NoError(t, err)
		return reply.Msg.Revision
	}
	read := func(date string) draftWithPrep {
		t.Helper()
		reply, err := client.GetPlan(ctx, connect.NewRequest(&v1.GetPlanRequest{WorkspaceId: owner.ID, FromDate: date, ToDate: date}))
		require.NoError(t, err)
		var result draftWithPrep
		require.NoError(t, json.Unmarshal([]byte(reply.Msg.DraftJson), &result))
		return result
	}
	add := internal.Draft{Occurrences: []internal.Occurrence{meal}}
	remove := internal.Draft{Unresolved: []internal.Unresolved{gap}}
	revision := apply(0, add)
	first := read(date).PrepHandoff
	require.NotNil(t, first)
	require.Len(t, first.Meals, 1)
	key, err := json.Marshal([3]string{owner.ID, date, meal.SlotName})
	require.NoError(t, err)
	require.Equal(t, fmt.Sprintf("prep-%x", sha256.Sum256(key)), first.Meals[0].ObjectID)
	require.Equal(t, 10, first.Meals[0].ActiveMinutes)

	// Losing access to kitchen equipment does not retire the saved source.
	kitchenWithoutStove, err := profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: owner.ID, ExpectedRevision: &initialKitchen.Revision})
	require.NoError(t, err)
	require.Nil(t, read(date).PrepHandoff)
	deletedRevision := apply(revision, remove)
	require.Equal(t, deletedRevision, apply(revision, remove))
	removed := read(date)
	require.Empty(t, removed.Occurrences)
	require.NotNil(t, removed.PrepHandoff)
	require.Empty(t, removed.PrepHandoff.Meals)
	require.Len(t, removed.PrepHandoff.Withdrawn, 1)
	withdrawn := removed.PrepHandoff.Withdrawn[0]
	require.Equal(t, first.Meals[0].ObjectID, withdrawn.ObjectID)
	require.Equal(t, first.Meals[0].PrepSlot, withdrawn.PrepSlot)
	require.Greater(t, withdrawn.Sequence, first.Sequence)
	require.Equal(t, "workspace-1.plan-2.profile-0", withdrawn.Revision)

	unrelated := gap
	unrelated.Date = unrelatedDate
	revision = apply(deletedRevision, internal.Draft{Unresolved: []internal.Unresolved{unrelated}})
	require.Nil(t, read(unrelatedDate).PrepHandoff)
	require.Equal(t, []internal.PrepWithdrawal{withdrawn}, read(date).PrepHandoff.Withdrawn)

	closeFirst()
	db, client, closeReopened := open()
	t.Cleanup(closeReopened)
	require.Equal(t, []internal.PrepWithdrawal{withdrawn}, read(date).PrepHandoff.Withdrawn)
	profiles = profile.NewService(profile.NewSQLiteRepository(db, clock))
	_, err = profiles.Apply(ctx, profile.ApplyInput{WorkspaceID: owner.ID, ExpectedRevision: &kitchenWithoutStove.Revision, Appliances: []string{"stove"}})
	require.NoError(t, err)
	revision = apply(revision, add)
	readded := read(date).PrepHandoff
	require.Len(t, readded.Meals, 1)
	require.NotEqual(t, withdrawn.ObjectID, readded.Meals[0].ObjectID)
	require.Equal(t, []internal.PrepWithdrawal{withdrawn}, readded.Withdrawn)

	replacement := meal
	replacement.RecipeID, replacement.RecipeRevision, replacement.RecipeName = untimed.ID, untimed.Revision, untimed.Name
	revision = apply(revision, internal.Draft{Occurrences: []internal.Occurrence{replacement}})
	afterReplacement := read(date).PrepHandoff
	require.Empty(t, afterReplacement.Meals)
	require.Len(t, afterReplacement.Withdrawn, 2)
	require.Equal(t, withdrawn, afterReplacement.Withdrawn[0])
	require.Equal(t, readded.Meals[0].ObjectID, afterReplacement.Withdrawn[1].ObjectID)
	require.Greater(t, afterReplacement.Withdrawn[1].Sequence, readded.Sequence)

	revision = apply(revision, add)
	beforeMove := read(date).PrepHandoff
	require.Len(t, beforeMove.Meals, 1)
	moved := meal
	moved.Date = unrelatedDate
	revision = apply(revision, internal.Draft{Occurrences: []internal.Occurrence{moved}, Unresolved: []internal.Unresolved{gap}})
	afterMove := read(date).PrepHandoff
	require.Empty(t, afterMove.Meals)
	require.Len(t, afterMove.Withdrawn, 3)
	require.Equal(t, afterReplacement.Withdrawn, afterMove.Withdrawn[:2])
	require.Equal(t, beforeMove.Meals[0].ObjectID, afterMove.Withdrawn[2].ObjectID)
	destination := read(unrelatedDate).PrepHandoff
	require.Len(t, destination.Meals, 1)
	require.NotEqual(t, beforeMove.Meals[0].ObjectID, destination.Meals[0].ObjectID)
	require.Empty(t, destination.Withdrawn)

	revision = apply(revision, add)
	moved.LeftoverSourceDate, moved.LeftoverSourceSlot = meal.Date, meal.SlotName
	apply(revision, internal.Draft{Occurrences: []internal.Occurrence{moved}})
	afterReuse := read(unrelatedDate).PrepHandoff
	require.Empty(t, afterReuse.Meals)
	require.Len(t, afterReuse.Withdrawn, 1)
	require.Equal(t, destination.Meals[0].ObjectID, afterReuse.Withdrawn[0].ObjectID)
	require.Greater(t, afterReuse.Withdrawn[0].Sequence, destination.Sequence)
}
