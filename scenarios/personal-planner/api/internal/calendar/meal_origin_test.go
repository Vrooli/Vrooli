package calendar

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/schedule"
)

func TestOwnerScopedMealOriginSurvivesCalendarEditsAndCancellation(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "calendar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db, schedule.System()).(EventRepository)
	ctx := eventOwnerContext("fixture-owner")
	origin := &MealOrigin{
		WorkspaceID: "fixture", PlannedDate: "2027-11-07", Slot: "Dinner & Prep", Purpose: "prep",
		PlanRevision: "42", RecipeID: "sesame", RecipeRevision: "7", MethodID: "stovetop",
		Timezone: "America/New_York",
	}
	event := Event{
		Title: "Sesame prep", Notes: "Initial note", Availability: "busy", MealOrigin: origin,
		Timezone: "America/New_York", StartAt: "2027-11-07T06:30:00Z", EndAt: "2027-11-07T07:00:00Z",
	}
	key := "nooch.fixture~2027-11-07~dinner%20%26%20prep~prep"
	if _, err := repo.CreateEvent(ctx, CreateEventInput{IdempotencyKey: key + "-different", Event: event}); !errors.As(err, new(ErrInvalidAllocation)) {
		t.Fatalf("accepted mismatched source command: %v", err)
	}
	created, err := repo.CreateEvent(ctx, CreateEventInput{IdempotencyKey: key, Event: event})
	if err != nil || created.MealOrigin == nil || *created.MealOrigin != *origin {
		t.Fatalf("creation lost source: %+v, %v", created, err)
	}
	event.ID = created.ID
	event.Notes = "Edited in calendar"
	event.StartAt, event.EndAt = "2027-11-08T06:30:00Z", "2027-11-08T07:00:00Z"
	mutatedOrigin := *origin
	mutatedOrigin.RecipeID = "other"
	event.MealOrigin = &mutatedOrigin
	updated, err := repo.UpdateEvent(ctx, UpdateEventInput{ExpectedRevision: 1, Event: event})
	if err != nil || updated.MealOrigin == nil || *updated.MealOrigin != *origin || updated.StartAt != event.StartAt {
		t.Fatalf("calendar updates changed the immutable Nooch origin: %+v, %v", updated, err)
	}
	if _, err := repo.SetEventCanceled(ctx, created.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	receipt, err := repo.GetEventByIdempotencyKey(ctx, key)
	if err != nil || !receipt.Canceled || receipt.Revision != 3 || receipt.EventKind != "prep" || receipt.MealOrigin == nil || *receipt.MealOrigin != *origin {
		t.Fatalf("reconciliation after unscheduling lost the source: %+v, %v", receipt, err)
	}
	if _, err := repo.GetEventByIdempotencyKey(eventOwnerContext("different-owner"), key); !errors.As(err, new(ErrEventNotFound)) {
		t.Fatalf("another owner read the command: %v", err)
	}
}
