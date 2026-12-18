package scenarioruntime

import (
	"context"
	"testing"

	"github.com/vrooli/vrooli/internal/testenv"
)

func TestLatestInstanceAppliesFiltersBeforeLimitingGeneration(t *testing.T) {
	ctx := t.Context()
	store := testenv.NewSQLiteStore(t, "runtime.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path})
	})
	for _, in := range []Instance{
		{Scenario: "example", Generation: 3, Status: StatusRunning},
		{Scenario: "example", Generation: 1, Status: StatusRunning},
		{Scenario: "example", Generation: 4, Status: StatusStopped},
		{Scenario: "example", Variant: "shadow", Generation: 5, Status: StatusRunning},
		{Scenario: "other", Generation: 6, Status: StatusRunning},
	} {
		if _, err := store.CreateInstance(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	query := InstanceFilter{Scenario: "example", Variant: DefaultVariant, LatestOnly: true, Statuses: ActiveInstanceStatuses()}
	rows, err := store.ListInstances(ctx, query)
	if err != nil || len(rows) != 1 || rows[0].Generation != 3 {
		t.Fatalf("latest active = %+v, %v", rows, err)
	}
	query.LatestOnly = false
	rows, err = store.ListInstances(ctx, query)
	if err != nil || len(rows) != 2 || rows[0].Generation != 3 || rows[1].Generation != 1 {
		t.Fatalf("full reconciliation = %+v, %v", rows, err)
	}
	for _, filter := range []InstanceFilter{{LatestOnly: true, Scenario: "example"}, {LatestOnly: true, Variant: DefaultVariant}} {
		if _, err := store.ListInstances(ctx, filter); err == nil {
			t.Fatalf("accepted cross-instance limit %+v", filter)
		}
	}
}
