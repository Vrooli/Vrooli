package runs_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/failures"
	"data-backup-manager/internal/runs"
	"data-backup-manager/internal/sources"
)

// outcomeOf is what the run made of a target at the disk usb.
func outcomeOf(t *testing.T, run runs.Run, target string) runs.TargetOutcome {
	t.Helper()
	for _, o := range run.Outcomes {
		if o.TargetID == target && o.DestinationID == "usb" {
			return o
		}
	}
	t.Fatalf("no outcome of %s in %+v", target, run.Outcomes)
	return runs.TargetOutcome{}
}

func TestAnEmptiedFolderPushesOutNoBackup(t *testing.T) {
	f := newFlakyPlan(t)
	f.run(runs.TriggerScheduler)
	f.sizes["a"] = 0
	for range 4 { // More often than the plan keeps snapshots.
		_, run := f.run(runs.TriggerScheduler)
		got := outcomeOf(t, run, "a")
		if got.Status != runs.OutcomeBlocked || got.FailureCode != failures.SourceEmpty || !strings.Contains(got.Error, "26 Dec 2026 (5000 bytes)") {
			t.Fatalf("outcome = %+v", got)
		}
		if other := outcomeOf(t, run, "b"); other.Status != runs.OutcomeSucceeded {
			t.Fatalf("the other target = %+v", other)
		}
	}
	if held := f.held["a>usb"]; !slices.Equal(held, []int{1}) {
		t.Fatalf("the store holds the snapshots of runs %v, want the one with something in it", held)
	}
	f.sizes["a"] = 7
	if _, run := f.run(runs.TriggerScheduler); outcomeOf(t, run, "a").Status != runs.OutcomeSucceeded {
		t.Fatal("it has something in it again and is not backed up")
	}
}

func TestWhatWasAlwaysEmptyIsBackedUp(t *testing.T) {
	f := newFlakyPlan(t)
	f.sizes["a"] = 0
	f.run(runs.TriggerScheduler)
	if _, run := f.run(runs.TriggerScheduler); run.Status != runs.RunCompleted {
		t.Fatalf("run = %+v", run)
	}
}

func TestNothingOlderIsRemovedAfterASuddenLoss(t *testing.T) {
	f := newFlakyPlan(t)
	f.run(runs.TriggerScheduler)
	f.run(runs.TriggerScheduler)
	f.sizes["a"] = 499
	for range 4 {
		if _, run := f.run(runs.TriggerScheduler); run.Status != runs.RunCompleted {
			t.Fatalf("run = %+v", run)
		}
	}
	if held := f.held["a>usb"]; !slices.Equal(held, []int{1, 2, 3, 4, 5, 6}) {
		t.Fatalf("the store holds the snapshots of runs %v, want all", held)
	}
	if held := f.held["b>usb"]; len(held) != 3 {
		t.Fatalf("the store holds %v of the other target, want the plan's 3", held)
	}
	shrunk, err := f.ListShrunk(t.Context())
	if err != nil || len(shrunk) != 2 || shrunk[0].TargetID != "a" || shrunk[0].Before != 5000 || shrunk[0].Now != 499 {
		t.Fatalf("shrunk = %+v, %v; want a at both disks", shrunk, err)
	}

	f.sizes["a"] = 2499 // Much more than was left, and still half of it gone.
	f.run(runs.TriggerScheduler)
	if held := f.held["a>usb"]; !slices.Equal(held, []int{1, 2, 3, 4, 5, 6, 7}) {
		t.Fatalf("the store holds the snapshots of runs %v, want all while half is missing", held)
	}

	f.sizes["a"] = 2500
	f.run(runs.TriggerScheduler)
	if shrunk, err = f.ListShrunk(t.Context()); err != nil || len(shrunk) != 0 {
		t.Fatalf("shrunk = %+v, %v; want none once the size is back", shrunk, err)
	}
	if held := f.held["a>usb"]; !slices.Equal(held, []int{6, 7, 8}) {
		t.Fatalf("the store holds the snapshots of runs %v, want the plan's 3 again", held)
	}
}

// days is on how many days the backups were made that the disk usb still holds.
func (f *flakyPlan) days(target string) int {
	days := map[string]bool{}
	for _, nth := range f.held[target+">usb"] {
		days[f.made[nth].Format("2006-01-02")] = true
	}
	return len(days)
}

func TestADatabaseKeepsAWeekUnderEveryPlan(t *testing.T) {
	f := newFlakyPlan(t)
	f.targets["a"] = runs.TargetForRun{ID: "a", Kind: sources.KindSQLite, Locator: "a"}
	for range 40 { // Three or four a day.
		f.run(runs.TriggerScheduler)
	}
	if f.days("a") != 7 || len(f.held["b>usb"]) != 3 {
		t.Fatalf("backups of %d days of the database, and %v of the folder; want 7, and the plan's 3", f.days("a"), f.held["b>usb"])
	}
	if !f.compressed["a>usb"] {
		t.Fatal("kopia stores each database in full every night unless told to compress")
	}
	f.runPlan("plan-2", runs.TriggerScheduler)
	if f.days("a") != 7 || len(f.held["b>usb"]) != 1 {
		t.Fatalf("after a plan that keeps one: %d days of the database, and %v of the folder; want 7, and 1", f.days("a"), f.held["b>usb"])
	}
	f.sizes["a"] = 2 << 30 // It has grown.
	f.runPlan("plan-2", runs.TriggerScheduler)
	if f.days("a") != 7 {
		t.Fatalf("growing cost the database its older backups, %d days are left", f.days("a"))
	}
}

// The numbers in the store are from a plan that keeps less. They must not hold
// while the first backup of a week is made.
func TestTheFirstBackupUnderTheWeekRemovesNothing(t *testing.T) {
	f := newFlakyPlan(t)
	f.runPlan("plan-2", runs.TriggerScheduler)
	f.clock.Advance(24 * time.Hour)
	f.targets["a"] = runs.TargetForRun{ID: "a", Kind: sources.KindSQLite, Locator: "a"}
	f.runPlan("plan-2", runs.TriggerScheduler)
	if held := f.held["a>usb"]; !slices.Equal(held, []int{1, 2}) {
		t.Fatalf("the store holds the snapshots of runs %v, want both", held)
	}
}

func TestALargeDatabaseKeepsWhatItsPlanSays(t *testing.T) {
	f := newFlakyPlan(t)
	f.targets["a"], f.sizes["a"] = runs.TargetForRun{ID: "a", Kind: sources.KindSQLite, Locator: "a"}, 2<<30
	for range 12 {
		f.run(runs.TriggerScheduler)
	}
	if held := f.held["a>usb"]; len(held) != 3 {
		t.Fatalf("the store holds %v, want the plan's 3", held)
	}
}
