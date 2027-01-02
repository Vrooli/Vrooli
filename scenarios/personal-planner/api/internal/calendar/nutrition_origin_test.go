package calendar

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/schedule"
)

func TestTypedNutritionOriginsReconcileThroughEditCancelAndRestore(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "calendar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db, schedule.System()).(EventRepository)
	service := NewEventService(repo)
	ctx := eventOwnerContext("nutrition-owner")

	for _, tc := range []struct {
		kind, recipeID, recipeRevision string
	}{
		{kind: "meal", recipeID: "tofu", recipeRevision: "4"},
		{kind: "prep", recipeID: "tofu", recipeRevision: "4"},
		{kind: "cook", recipeID: "tofu", recipeRevision: "4"},
		{kind: "shopping"},
		{kind: "fast"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			origin := &NutritionOrigin{
				ContractVersion: 1, WorkspaceID: "home", SourceEventID: tc.kind + ":2026-11-01:dinner",
				EventKind: tc.kind, PlanRevision: "12", RecipeID: tc.recipeID, RecipeRevision: tc.recipeRevision,
			}
			input := CreateEventInput{IdempotencyKey: "nutrition.v1.home." + tc.kind, Event: Event{
				Title: "Review Nutrition " + tc.kind, EventKind: tc.kind, Subject: "Nutrition plan", Notes: "Initial proposal",
				Availability: "busy", Timezone: "America/New_York", StartAt: "2026-11-01T01:30:00-04:00",
				EndAt: "2026-11-01T01:50:00-04:00", NutritionOrigin: origin,
			}}
			created, err := service.Create(ctx, input)
			if err != nil || created.NutritionOrigin == nil || *created.NutritionOrigin != *origin {
				t.Fatalf("create typed origin = %+v, %v", created, err)
			}
			reopened, err := repo.GetEventByIdempotencyKey(ctx, input.IdempotencyKey)
			if err != nil || reopened.ID != created.ID || reopened.NutritionOrigin == nil || *reopened.NutritionOrigin != *origin {
				t.Fatalf("reopen by stable source = %+v, %v", reopened, err)
			}
			retry, err := service.Create(ctx, input)
			if err != nil || retry.ID != created.ID || retry.Revision != 1 {
				t.Fatalf("idempotent reopen created a duplicate: %+v, %v", retry, err)
			}
			otherOwnerEvent, err := service.Create(eventOwnerContext("different-nutrition-owner"), input)
			if err != nil || otherOwnerEvent.ID == created.ID {
				t.Fatalf("typed source key was not scoped to the verified owner: %+v, %v", otherOwnerEvent, err)
			}

			edit := UpdateEventInput{ExpectedRevision: 1, Event: created}
			edit.Event.Title = "Owner reviewed " + tc.kind
			edit.Event.Notes = "Owner edit"
			edit.Event.StartAt, edit.Event.EndAt = "2026-11-01T06:30:00Z", "2026-11-01T06:55:00Z"
			rewrite := edit
			rewrite.Event.NutritionOrigin = &NutritionOrigin{
				ContractVersion: 1, WorkspaceID: "other", SourceEventID: "rewritten",
				EventKind: tc.kind, PlanRevision: "13",
			}
			if _, err := service.Update(ctx, rewrite); err == nil {
				t.Fatal("typed provenance rewrite should be rejected")
			}
			edit.Event.NutritionOrigin = nil
			updated, err := service.Update(ctx, edit)
			if err != nil || updated.Revision != 2 || updated.Title != edit.Event.Title || updated.NutritionOrigin == nil || *updated.NutritionOrigin != *origin {
				t.Fatalf("edit failed to preserve immutable provenance: %+v, %v", updated, err)
			}
			canceled, err := service.SetCanceled(ctx, created.ID, updated.Revision, true)
			if err != nil || !canceled.Canceled || canceled.Revision != 3 || canceled.NutritionOrigin == nil || *canceled.NutritionOrigin != *origin {
				t.Fatalf("cancel lost typed provenance: %+v, %v", canceled, err)
			}
			reopened, err = repo.GetEventByIdempotencyKey(ctx, input.IdempotencyKey)
			if err != nil || !reopened.Canceled || reopened.ID != created.ID || reopened.Revision != 3 {
				t.Fatalf("canceled event was not reconcilable: %+v, %v", reopened, err)
			}
			restored, err := service.SetCanceled(ctx, created.ID, canceled.Revision, false)
			if err != nil || restored.Canceled || restored.Revision != 4 || restored.ID != created.ID || restored.NutritionOrigin == nil || *restored.NutritionOrigin != *origin {
				t.Fatalf("restore changed identity or provenance: %+v, %v", restored, err)
			}
		})
	}
}
