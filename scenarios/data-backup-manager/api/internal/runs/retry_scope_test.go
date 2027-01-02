package runs_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/runs"
	runsmocks "data-backup-manager/internal/runs/mocks"
	"data-backup-manager/internal/sources"
	sourcesmocks "data-backup-manager/internal/sources/mocks"
	"data-backup-manager/internal/testutil/mocks"

	"github.com/vrooli/api-core/scheduletest"
)

// flakyPlan backs up targets a and b to disks usb and nas, keeping three
// snapshots of each. Its second plan does the same and keeps one. A pair named in broken gets no snapshot.
type flakyPlan struct {
	runs.Service
	t          *testing.T
	clock      *scheduletest.FakeClock
	targets    map[string]runs.TargetForRun
	broken     map[string]error // By "target>destination".
	captured   []string
	compressed map[string]bool                   // By "target>destination".
	keeps      map[string]engine.RetentionPolicy // The numbers in the store, by "target>destination".
	held       map[string][]int                  // The snapshots in the store, by the run that made them.
	sizes      map[string]int64                  // What there is to back up, by target.
	made       map[int]time.Time                 // When each run was.
	nth        int                               // The run now going, from 1.
}

// errCutOff ends a snapshot that is in the store all the same.
var errCutOff = errors.New("cut off after the snapshot was written")

func newFlakyPlan(t *testing.T) *flakyPlan {
	t.Helper()
	f := &flakyPlan{t: t, clock: scheduletest.New(time.Date(2026, 12, 26, 4, 0, 0, 0, time.UTC)), broken: map[string]error{}, keeps: map[string]engine.RetentionPolicy{}, made: map[int]time.Time{}, compressed: map[string]bool{}, held: map[string][]int{}, sizes: map[string]int64{"a": 5000, "b": 5000}}
	f.targets = map[string]runs.TargetForRun{
		"a": {ID: "a", Kind: sources.KindFilesystem, Locator: "a"}, "b": {ID: "b", Kind: sources.KindFilesystem, Locator: "b"},
	}
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"a", "b"}, DestinationIDs: []string{"usb", "nas"}, KeepLatest: 3}
	other := plan
	other.ID, other.KeepLatest = "plan-2", 1
	pair := func(repo, path string) string {
		target, _, _ := strings.Cut(filepath.Base(path), "_")
		return target + ">" + repo
	}
	kopia := &mocks.FakeKopiaEngine{}
	expire := func(source string) {
		keep, days, latest := f.keeps[source], map[string]bool{}, 0
		if keep == (engine.RetentionPolicy{}) {
			return
		}
		var stay []int
		for _, nth := range slices.Backward(f.held[source]) {
			day := f.made[nth].Format(time.DateOnly)
			if latest++; latest <= keep.KeepLatest || !days[day] && len(days) < keep.KeepDaily {
				stay = append(stay, nth)
			}
			days[day] = true
		}
		slices.Reverse(stay)
		f.held[source] = stay
	}
	// Like kopia, a new snapshot pushes out old ones by the numbers in the store.
	kopia.SnapshotCreateFn = func(_ context.Context, repo, path string, meta engine.SnapshotMetadata) (engine.Snapshot, error) {
		this := pair(repo, path)
		f.captured = append(f.captured, this)
		f.compressed[this] = meta.Compress
		if meta.Keep != (engine.RetentionPolicy{}) {
			f.keeps[this] = meta.Keep
		}
		err := f.broken[this]
		if err == nil || errors.Is(err, errCutOff) {
			f.held[this] = append(f.held[this], f.nth)
			expire(this)
		}
		return engine.Snapshot{ID: this, Source: this}, err
	}
	kopia.ApplyRetentionFn = func(_ context.Context, _, source string, policy engine.RetentionPolicy) (int, error) {
		f.keeps[source] = policy
		expire(source)
		return len(f.held[source]), nil
	}
	capture := func(_ context.Context, spec sources.CaptureSpec) (sources.Artifact, error) {
		return sources.Artifact{Path: spec.StageDir, Bytes: f.sizes[spec.Locator]}, nil
	}
	f.Service = runs.NewService(runs.Deps{
		Repo:         runs.NewSQLiteRepository(newRunsDB(t), f.clock),
		Plans:        &runsmocks.FakePlanLookup{Plans: map[string]runs.PlanForRun{plan.ID: plan, other.ID: other}},
		Targets:      &runsmocks.FakeTargetLookup{Targets: f.targets},
		Destinations: &runsmocks.FakeDestinationLookup{Destinations: map[string]runs.DestinationForRun{"usb": {ID: "usb", Name: "usb"}, "nas": {ID: "nas", Name: "nas"}}},
		Engine:       kopia, Sources: sources.NewRegistry(&sourcesmocks.FakeCapturer{SourceKind: sources.KindFilesystem, CaptureFn: capture}, &sourcesmocks.FakeCapturer{SourceKind: sources.KindSQLite, CaptureFn: capture}),
		Events: &runsmocks.FakeEventSink{}, Clock: f.clock, StagingRoot: t.TempDir(), Executor: runsmocks.NewSyncExecutor(),
		TargetConcurrency: 1,
	})
	return f
}

// run starts one and returns what it tried to back up and how it ended.
func (f *flakyPlan) run(trigger runs.TriggerSource) ([]string, runs.Run) {
	f.t.Helper()
	return f.runPlan("plan-1", trigger)
}

func (f *flakyPlan) runPlan(plan string, trigger runs.TriggerSource) ([]string, runs.Run) {
	f.t.Helper()
	f.captured = nil
	f.nth++
	f.clock.Advance(7 * time.Hour) // Longer than any wait between retries.
	f.made[f.nth] = f.clock.Now()
	started, err := f.TriggerRun(f.t.Context(), plan, trigger)
	if err != nil {
		f.t.Fatalf("%s: %v", trigger, err)
	}
	ended, err := f.GetRun(f.t.Context(), started.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	slices.Sort(f.captured)
	return f.captured, ended
}

var everyPair = []string{"a>nas", "a>usb", "b>nas", "b>usb"}

func TestARetryBacksUpOnlyWhatIsStillMissing(t *testing.T) {
	f := newFlakyPlan(t)
	f.broken["b>usb"], f.broken["b>nas"] = errors.New("no answer"), errors.New("no answer")
	if got, run := f.run(runs.TriggerScheduler); !slices.Equal(got, everyPair) || run.Status != runs.RunPartialFailed {
		t.Fatalf("the planned run tried %v and is %s", got, run.Status)
	}
	delete(f.broken, "b>nas")
	got, run := f.run(runs.TriggerRetry)
	if !slices.Equal(got, []string{"b>nas", "b>usb"}) || len(run.Outcomes) != 2 || run.Status != runs.RunPartialFailed {
		t.Fatalf("the first retry tried %v: %+v", got, run)
	}
	delete(f.broken, "b>usb")
	if got, run = f.run(runs.TriggerRetry); !slices.Equal(got, []string{"b>usb"}) || run.Status != runs.RunCompleted {
		t.Fatalf("the second retry tried %v and is %s, want only what both runs before left open", got, run.Status)
	}
	if got, _ = f.run(runs.TriggerScheduler); !slices.Equal(got, everyPair) {
		t.Fatalf("the next planned run tried %v, want everything", got)
	}
}

func TestNothingIsRetriedWhenNothingIsMissing(t *testing.T) {
	f := newFlakyPlan(t)
	f.run(runs.TriggerScheduler)
	var nothing runs.ErrNothingToRetry
	if _, err := f.TriggerRun(t.Context(), "plan-1", runs.TriggerRetry); !errors.As(err, &nothing) {
		t.Fatalf("err = %v, want ErrNothingToRetry", err)
	}
	if list, err := f.ListRuns(t.Context(), "plan-1", 10); err != nil || len(list) != 1 {
		t.Fatalf("%d runs, %v; want the planned one alone", len(list), err)
	}
}

// A snapshot can be in the store although its run could not see that it
// succeeded. A retry makes another one then, and that must not push out the
// oldest snapshot of an earlier day.
func TestRetriesPushOutNoOlderSnapshot(t *testing.T) {
	f := newFlakyPlan(t)
	for range 3 {
		f.run(runs.TriggerScheduler)
	}
	f.broken["b>usb"] = errCutOff
	f.run(runs.TriggerScheduler)
	f.run(runs.TriggerRetry)
	if held := f.held["a>usb"]; !slices.Equal(held, []int{2, 3, 4}) {
		t.Fatalf("a retry changed what is kept of something it did not back up: %v", held)
	}
	delete(f.broken, "b>usb")
	f.run(runs.TriggerRetry)
	if held := f.held["b>usb"]; !slices.Equal(held, []int{2, 3, 4, 5, 6}) {
		t.Fatalf("after two retries the store holds the snapshots of runs %v, want 2 and 3 still there", held)
	}
	f.run(runs.TriggerScheduler)
	if held := f.held["b>usb"]; len(held) != 3 {
		t.Fatalf("after the next planned run the store holds %v, want the plan's 3", held)
	}
}

// The healthy part of a plan was backed up again every minute for as long as
// another part could not be.
func TestARetryThatHelpsOnlyPartlyIsHeldBackToo(t *testing.T) {
	f := newFlakyPlan(t)
	f.broken["b>usb"] = errors.New("no answer")
	f.run(runs.TriggerScheduler)
	f.run(runs.TriggerRetry)
	f.clock.Advance(time.Minute)
	_, err := f.TriggerRun(t.Context(), "plan-1", runs.TriggerRetry)
	wantHeld(t, err, 1, 4*time.Minute, f.clock)
}
