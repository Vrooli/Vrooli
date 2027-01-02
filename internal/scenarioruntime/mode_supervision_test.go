package scenarioruntime

import (
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/testenv"
)

func TestModeSupervisionAndItsRecordAreOneTransaction(t *testing.T) {
	ctx := t.Context()
	store := testenv.NewSQLiteStore(t, "runtime.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(ctx, Config{DBPath: path})
	})
	manual, err := store.CreateLease(ctx, Instance{Scenario: "mail", Status: StatusRunning, SupervisionPolicy: SupervisionPolicyManual}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	request := []ModeSupervision{{InstanceID: manual.InstanceID, Generation: manual.Generation, Policy: SupervisionPolicyDemand}}
	check := func(policy string) {
		t.Helper()
		got, err := store.GetInstance(ctx, manual.InstanceID)
		if err != nil || got.SupervisionPolicy != policy {
			t.Fatalf("policy = %q, want %q, err %v", got.SupervisionPolicy, policy, err)
		}
	}
	// A failure at the last write must roll back both the policy and idle window.
	if _, err = store.db.ExecContext(ctx, `CREATE TRIGGER fail_mode_event BEFORE INSERT ON runtime_events WHEN NEW.event_type = 'mode_supervision' BEGIN SELECT RAISE(ABORT, 'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyModeSupervision(ctx, "first", request); err == nil {
		t.Fatal("migration succeeded without undo evidence")
	}
	check(SupervisionPolicyManual)
	var n int
	if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM runtime_demand_idle_windows").Scan(&n); err != nil || n != 0 {
		t.Fatalf("idle windows = %d, error %v", n, err)
	}
	if _, err = store.db.ExecContext(ctx, "DROP TRIGGER fail_mode_event"); err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyModeSupervision(ctx, "second", request); err != nil {
		t.Fatal(err)
	}
	check(SupervisionPolicyDemand)
	if err := store.RestoreModeSupervision(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	check(SupervisionPolicyDemand)
	for range 2 {
		if err := store.RestoreModeSupervision(ctx, "second"); err != nil {
			t.Fatal(err)
		}
		check(SupervisionPolicyManual)
	}
}
