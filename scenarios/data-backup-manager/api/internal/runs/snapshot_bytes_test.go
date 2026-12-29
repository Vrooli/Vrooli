package runs_test

import (
	"testing"
	"time"

	"data-backup-manager/internal/runs"

	"github.com/vrooli/api-core/scheduletest"
)

func TestSnapshotBytesAreThoseOfTheRunThatMadeTheSnapshot(t *testing.T) {
	repo := runs.NewSQLiteRepository(newRunsDB(t), scheduletest.New(time.Time{}))
	run, err := repo.CreateRun(t.Context(), runs.Run{PlanID: "plan-a", Trigger: runs.TriggerScheduler})
	if err != nil {
		t.Fatal(err)
	}
	for destination, bytes := range map[string]int64{"usb": 175_000_000_000, "nas": 7} {
		if err := repo.SaveOutcome(t.Context(), run.ID, runs.TargetOutcome{
			TargetID: "t1", DestinationID: destination, SnapshotID: "snap", Bytes: bytes, Status: runs.OutcomeSucceeded, StartedAt: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	sizes := repo.(runs.SnapshotSizeReader)
	if got, err := sizes.SnapshotBytes(t.Context(), "usb", "snap"); err != nil || got != 175_000_000_000 {
		t.Fatalf("size = %d, %v", got, err)
	}
	if got, err := sizes.SnapshotBytes(t.Context(), "usb", "made elsewhere"); err != nil || got != 0 {
		t.Fatalf("size of an unknown snapshot = %d, %v; want 0", got, err)
	}
}
