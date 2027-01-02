package workbackup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeBackend struct {
	dests        []Destination
	targets      []Target
	plans        []Plan
	ready        bool
	incidents    []Incident
	registerErr  error
	created      int
	registered   int
	triggered    int
	preflights   int
	gets         int
	runErr       error
	runs         map[string]Run
	status       TargetStatus
	hasStatus    bool
	statusErr    error
	verifies     []Verification
	verifyErr    error
	drills       []Drill
	drillsErr    error
	drillReady   DrillPreview
	drillPrevErr error
	newDrill     Drill
	drillErr     error
	drilled      int
}

func (f *fakeBackend) Destinations(context.Context) ([]Destination, error) { return f.dests, nil }
func (f *fakeBackend) Targets(context.Context, string) ([]Target, error)   { return f.targets, nil }
func (f *fakeBackend) RegisterTarget(_ context.Context, target Target) (Target, error) {
	if f.registerErr != nil {
		return Target{}, f.registerErr
	}
	f.registered++
	if target.ID == "" {
		target.ID = "target-apps"
	}
	f.targets = append(f.targets, target)
	return target, nil
}
func (f *fakeBackend) Plans(context.Context) ([]Plan, error) { return f.plans, nil }
func (f *fakeBackend) CreatePlan(_ context.Context, name string, targetIDs, destinationIDs []string) (Plan, error) {
	f.created++
	plan := Plan{ID: "plan-new", Name: name, TargetIDs: targetIDs, DestinationIDs: destinationIDs, Schedule: "", Enabled: true}
	f.plans = append(f.plans, plan)
	return plan, nil
}
func (f *fakeBackend) Preflight(context.Context, string) (bool, []Incident, error) {
	f.preflights++
	return f.ready, f.incidents, nil
}
func (f *fakeBackend) TriggerRun(_ context.Context, planID string) (Run, error) {
	f.triggered++
	id := "run-1"
	if f.triggered > 1 {
		id = "run-" + string(rune('0'+f.triggered))
	}
	if f.runs == nil {
		f.runs = map[string]Run{}
	}
	run := Run{ID: id, PlanID: planID, Status: "waiting"}
	f.runs[id] = run
	return run, nil
}
func (f *fakeBackend) GetRun(_ context.Context, runID string) (Run, error) {
	f.gets++
	if f.runErr != nil {
		return Run{}, f.runErr
	}
	run, ok := f.runs[runID]
	if !ok {
		return Run{}, ErrRunNotFound
	}
	return run, nil
}

func (f *fakeBackend) TargetStatus(context.Context, string) (TargetStatus, bool, error) {
	return f.status, f.hasStatus, f.statusErr
}
func (f *fakeBackend) Verifications(context.Context, string) ([]Verification, error) {
	return f.verifies, f.verifyErr
}
func (f *fakeBackend) Drills(context.Context, string, string) ([]Drill, error) {
	return f.drills, f.drillsErr
}
func (f *fakeBackend) PreviewDrill(context.Context, string, string, string) (DrillPreview, error) {
	return f.drillReady, f.drillPrevErr
}
func (f *fakeBackend) RunDrill(context.Context, string, string, string, string) (Drill, error) {
	f.drilled++
	return f.newDrill, f.drillErr
}

func fixture(t *testing.T) (*Service, *fakeBackend, string) {
	t.Helper()
	apps := t.TempDir()
	if err := os.MkdirAll(filepath.Join(apps, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apps, "notes", "page.txt"), []byte("work"), 0o600); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{
		dests: []Destination{{ID: "usb", Name: "USB disk"}},
		ready: true,
		runs: map[string]Run{
			"run-done": {ID: "run-done", PlanID: "plan-new", Status: "partial", Finished: true, Succeeded: false,
				Outcomes: []Outcome{{TargetID: "target-apps", Status: "saved"}, {TargetID: "other", Status: "failed", Error: "the drive disconnected"}}},
		},
	}
	service := &Service{
		Backend: backend, AppsRoot: apps, StateDir: t.TempDir(),
		ManagePage: func(context.Context, string) string { return "http://localhost/copies" },
	}
	if err := service.writeReceipts(receipt{Runs: map[string]receiptRun{
		"prior": {RunID: "run-done", DestinationID: "usb"},
	}}); err != nil {
		t.Fatal(err)
	}
	return service, backend, apps
}

func TestPlanNeedsAppDataAndADestination(t *testing.T) {
	s, backend, apps := fixture(t)
	if err := os.RemoveAll(filepath.Join(apps, "notes")); err != nil {
		t.Fatal(err)
	}
	preview, err := s.Plan(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Blocked || preview.Reason == "" {
		t.Fatalf("no work preview = %+v", preview)
	}
	read := s.Get(context.Background())
	if !read.Available || read.HasWork || len(read.Destinations) != 1 || read.ManageHref == "" {
		t.Fatalf("read = %+v", read)
	}
	backend.dests = nil
	preview, err = s.Plan(context.Background(), "")
	if err != nil || !preview.Blocked {
		t.Fatalf("no destination preview = %+v, %v", preview, err)
	}
}

func TestStartPreviewsCreatesManualPlanAndIsIdempotent(t *testing.T) {
	s, backend, _ := fixture(t)
	ctx := context.Background()
	preview, err := s.Plan(ctx, "usb")
	if err != nil {
		t.Fatal(err)
	}
	if preview.Blocked || preview.Digest == "" || !preview.CreatesPlan || preview.PlanID != "" || preview.Destination != "USB disk" {
		t.Fatalf("preview = %+v", preview)
	}
	if _, _, err := s.Start(ctx, "usb", "wrong", "key-1"); !errors.Is(err, ErrPreviewChanged) {
		t.Fatalf("changed preview = %v", err)
	}
	if backend.registered != 0 || backend.created != 0 || backend.triggered != 0 {
		t.Fatalf("a refused preview changed state: %+v", backend)
	}
	runID, reused, err := s.Start(ctx, "usb", preview.Digest, "key-1")
	if err != nil || runID != "run-1" || reused {
		t.Fatalf("start = %q, %v, %v", runID, reused, err)
	}
	if backend.registered != 1 || backend.created != 1 || backend.preflights != 1 || backend.triggered != 1 {
		t.Fatalf("backend calls = %+v", backend)
	}
	like := backend.targets[0]
	if like.Owner != Owner || like.Name != Name || like.Kind != Kind || like.Locator != s.AppsRoot {
		t.Fatalf("registered target = %+v", like)
	}
	again, reused, err := s.Start(ctx, "usb", preview.Digest, "key-1")
	if err != nil || again != "run-1" || !reused || backend.triggered != 1 {
		t.Fatalf("retry = %q, %v, %v, triggers %d", again, reused, err, backend.triggered)
	}
	// A second explicit request reuses the exact manual plan and makes another run.
	next, err := s.Plan(ctx, "usb")
	if err != nil || next.PlanID != "plan-new" || next.CreatesPlan {
		t.Fatalf("plan after start = %+v, %v", next, err)
	}
	second, _, err := s.Start(ctx, "usb", next.Digest, "key-2")
	if err != nil || second == "run-1" || backend.created != 1 || backend.triggered != 2 {
		t.Fatalf("second = %q, %v, created %d triggers %d", second, err, backend.created, backend.triggered)
	}
}

func TestStartStopsOnPreflightAndChangedTarget(t *testing.T) {
	s, backend, _ := fixture(t)
	ctx := context.Background()
	preview, err := s.Plan(ctx, "usb")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Start(ctx, "usb", preview.Digest, "key"); err != nil {
		t.Fatalf("initial start: %v", err)
	}
	backend.triggered = 0
	backend.ready = false
	backend.incidents = []Incident{{Code: "credential_missing", Message: "The backup place is locked.", NextAction: "Unlock it in Data Backup Manager."}}
	blocked, err := s.Plan(ctx, "usb")
	if err != nil || !blocked.Blocked || blocked.Reason == "" {
		t.Fatalf("blocked preview = %+v, %v", blocked, err)
	}
	if _, _, err := s.Start(ctx, "usb", preview.Digest, "key-2"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("start while blocked = %v", err)
	}
	if backend.triggered != 0 {
		t.Fatalf("started while preflight was blocked: %d", backend.triggered)
	}
	backend.ready = true
	backend.registered = 0
	backend.targets = []Target{{ID: "existing", Owner: Owner, Name: Name, Kind: Kind, Locator: "/somewhere/else"}}
	mismatch, err := s.Plan(ctx, "usb")
	if err != nil || !mismatch.Blocked {
		t.Fatalf("mismatched target preview = %+v, %v", mismatch, err)
	}
}

func TestRunReportsPartialOutcomesAndUnavailable(t *testing.T) {
	s, backend, _ := fixture(t)
	ctx := context.Background()
	run, err := s.Run(ctx, "run-done")
	if err != nil || !run.Finished || run.Succeeded || run.Status != "partial" || len(run.Outcomes) != 2 || run.Outcomes[1].Error == "" {
		t.Fatalf("run = %+v, %v", run, err)
	}
	// A run id this app never started is refused before asking the backend.
	before := backend.gets
	if _, err := s.Run(ctx, "foreign-run"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("foreign run = %v", err)
	}
	if backend.gets != before {
		t.Fatalf("foreign run reached backend %d times", backend.gets-before)
	}
	backend.runs = nil
	if _, err := s.Run(ctx, "missing"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("unknown run = %v", err)
	}
	// Upstream failure text is not returned; it is a typed unavailable answer.
	backend.runErr = errors.New("data-backup-manager private internal detail")
	if _, err := s.Run(ctx, "run-done"); !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), "private") {
		t.Fatalf("upstream failure = %v", err)
	}
	backend.runErr = nil
	backend.runs = map[string]Run{"run-done": {ID: "run-other", PlanID: "plan-new", Status: "waiting"}}
	if _, err := s.Run(ctx, "run-done"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("wrong run answer = %v", err)
	}
	s.Backend = nil
	read := s.Get(ctx)
	if read.Available || read.Trouble == "" {
		t.Fatalf("unavailable read = %+v", read)
	}
	if _, err := s.Run(ctx, "run-done"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unavailable run = %v", err)
	}
}

func TestRunOwnsRunsStartedInThisProcessEvenWithoutStateDir(t *testing.T) {
	s, backend, _ := fixture(t)
	s.StateDir = ""
	ctx := context.Background()
	preview, err := s.Plan(ctx, "usb")
	if err != nil {
		t.Fatal(err)
	}
	runID, _, err := s.Start(ctx, "usb", preview.Digest, "key-memory")
	if err != nil {
		t.Fatal(err)
	}
	backend.runs = map[string]Run{runID: {ID: runID, PlanID: "plan-new", Status: "waiting"}}
	if run, err := s.Run(ctx, runID); err != nil || run.ID != runID {
		t.Fatalf("owned run = %+v, %v", run, err)
	}
	if _, err := s.Run(ctx, "another-run"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("unowned run = %v", err)
	}
}

func checkFixture(t *testing.T) (*Service, *fakeBackend, string, time.Time) {
	t.Helper()
	s, backend, _ := fixture(t)
	savedAt := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	backend.targets = []Target{{ID: "target-apps", Owner: Owner, Name: Name, Kind: Kind, Locator: s.AppsRoot}}
	backend.plans = []Plan{{ID: "plan-1", Name: PlanName, TargetIDs: []string{"target-apps"}, DestinationIDs: []string{"usb"}}}
	backend.hasStatus = true
	backend.status = TargetStatus{TargetID: "target-apps", LastSuccessAt: savedAt}
	backend.drillReady = DrillPreview{Eligible: true, PlanID: "plan-1", TargetID: "target-apps", DestinationID: "usb", SnapshotID: "snap-2"}
	preview, err := s.Plan(context.Background(), "usb")
	if err != nil || preview.Blocked || preview.PlanID != "plan-1" {
		t.Fatalf("plan = %+v, %v", preview, err)
	}
	return s, backend, preview.Digest, savedAt
}

func TestCheckReportsFreshnessAndOnlyThisDestinationsProof(t *testing.T) {
	s, backend, _, savedAt := checkFixture(t)
	ctx := context.Background()
	backend.verifies = []Verification{{ID: "v-other", TargetID: "target-apps", DestinationID: "other", SnapshotID: "snap-2", At: savedAt.Add(time.Hour)}}
	check := s.Check(ctx, "usb")
	if !check.Available || !check.Saved || check.Status != "never" || !check.CanCheck || check.Current {
		t.Fatalf("never check = %+v", check)
	}
	if !check.SavedAt.Equal(savedAt) || check.LatestSnapshotID != "snap-2" || !check.VerifiedAt.IsZero() {
		t.Fatalf("freshness = %+v", check)
	}
	backend.verifies = append(backend.verifies, Verification{
		ID: "v-1", TargetID: "target-apps", DestinationID: "usb", SnapshotID: "snap-1", At: savedAt.Add(2 * time.Hour),
	})
	check = s.Check(ctx, "usb")
	if check.Status != "verified" || check.Current || check.VerifiedSnapshotID != "snap-1" || check.VerifiedAt.IsZero() {
		t.Fatalf("older proof = %+v", check)
	}
	backend.verifies = append(backend.verifies, Verification{
		ID: "v-2", TargetID: "target-apps", DestinationID: "usb", SnapshotID: "snap-2", At: savedAt.Add(3 * time.Hour),
	})
	check = s.Check(ctx, "usb")
	if check.Status != "verified" || !check.Current || check.VerifiedSnapshotID != "snap-2" {
		t.Fatalf("current proof = %+v", check)
	}
	read := s.Get(ctx)
	if read.RestoreHref == "" || read.ManageHref == "" || !read.LastCopyAt.Equal(savedAt) {
		t.Fatalf("read = %+v", read)
	}
}

func TestCheckShowsLatestFailedInterruptedAndUnknownStates(t *testing.T) {
	s, backend, digest, savedAt := checkFixture(t)
	ctx := context.Background()
	backend.verifies = []Verification{{ID: "v-1", TargetID: "target-apps", DestinationID: "usb", SnapshotID: "snap-2", At: savedAt.Add(time.Hour)}}
	backend.drills = []Drill{{ID: "check-failed", PlanID: "plan-1", TargetID: "target-apps", DestinationID: "usb",
		SnapshotID: "snap-2", Status: "failed", Error: "The drive disconnected.", NextAction: "Reconnect it.",
		RequestedAt: savedAt.Add(2 * time.Hour)}}
	check := s.Check(ctx, "usb")
	if check.Status != "failed" || check.Current || !check.CanCheck || check.Message == "" || check.NextAction == "" || check.VerifiedAt.IsZero() {
		t.Fatalf("failed check = %+v", check)
	}
	backend.drills = []Drill{{ID: "check-stop", PlanID: "plan-1", TargetID: "target-apps", DestinationID: "usb",
		SnapshotID: "snap-2", Status: "not_tested", Error: "It was interrupted.", RequestedAt: savedAt.Add(2 * time.Hour)}}
	check = s.Check(ctx, "usb")
	if check.Status != "interrupted" || check.Current || !check.CanCheck || check.Message == "" {
		t.Fatalf("interrupted check = %+v", check)
	}
	backend.drills = []Drill{{ID: "check-odd", PlanID: "plan-1", TargetID: "target-apps", DestinationID: "usb", Status: "unknown"}}
	check = s.Check(ctx, "usb")
	if check.Status != "unknown" || check.CanCheck || check.Current || check.Message == "" {
		t.Fatalf("unknown check = %+v", check)
	}
	backend.drills = []Drill{{ID: "check-live", PlanID: "plan-1", TargetID: "target-apps", DestinationID: "usb",
		Status: "requested", RequestedAt: savedAt.Add(2 * time.Hour)}}
	check = s.Check(ctx, "usb")
	if check.Status != "checking" || check.CheckID != "check-live" || check.CanCheck || check.Current {
		t.Fatalf("checking = %+v", check)
	}
	// A check for another destination is not evidence about this one.
	backend.drills = []Drill{{ID: "check-other", PlanID: "plan-1", TargetID: "target-apps", DestinationID: "other", Status: "failed"}}
	check = s.Check(ctx, "usb")
	if check.Status != "verified" || !check.Current {
		t.Fatalf("other destination leaked = %+v", check)
	}
	backend.newDrill = Drill{ID: "check-after", PlanID: "plan-1", TargetID: "target-apps", DestinationID: "usb", Status: "requested"}
	if _, _, err := s.StartCheck(ctx, "usb", digest, "key"); err != nil {
		t.Fatalf("start after ignored drill = %v", err)
	}
}

func TestStartCheckRechecksIdentityAndIsIdempotent(t *testing.T) {
	s, backend, digest, _ := checkFixture(t)
	ctx := context.Background()
	backend.newDrill = Drill{ID: "check-1", PlanID: "plan-1", TargetID: "target-apps", DestinationID: "usb", Status: "requested"}
	id, reused, err := s.StartCheck(ctx, "usb", digest, "key-1")
	if err != nil || id != "check-1" || reused || backend.drilled != 1 {
		t.Fatalf("start = %q, %v, %v, drills %d", id, reused, err, backend.drilled)
	}
	again, reused, err := s.StartCheck(ctx, "usb", digest, "key-1")
	if err != nil || again != "check-1" || !reused || backend.drilled != 1 {
		t.Fatalf("retry = %q, %v, %v, drills %d", again, reused, err, backend.drilled)
	}
	if _, _, err := s.StartCheck(ctx, "usb", "other-digest", "key-1"); !errors.Is(err, ErrPreviewChanged) {
		t.Fatalf("same key changed request = %v", err)
	}
	if _, _, err := s.StartCheck(ctx, "usb", "other-digest", "key-2"); !errors.Is(err, ErrPreviewChanged) {
		t.Fatalf("stale digest = %v", err)
	}
	backend.drills = []Drill{{ID: "check-active", PlanID: "plan-1", TargetID: "target-apps", DestinationID: "usb",
		Status: "running"}}
	id, reused, err = s.StartCheck(ctx, "usb", digest, "key-3")
	if err != nil || id != "check-active" || !reused || backend.drilled != 1 {
		t.Fatalf("active check = %q, %v, %v, drills %d", id, reused, err, backend.drilled)
	}
	backend.drills = nil
	backend.newDrill = Drill{ID: "check-stale", PlanID: "plan-1", TargetID: "target-apps", DestinationID: "other", Status: "requested"}
	if _, _, err := s.StartCheck(ctx, "usb", digest, "key-4"); !errors.Is(err, ErrStale) {
		t.Fatalf("wrong destination answer = %v", err)
	}
	backend.targets = []Target{{ID: "target-apps", Owner: Owner, Name: Name, Kind: Kind, Locator: "/somewhere/else"}}
	if check := s.Check(ctx, "usb"); check.Status != "stale" || check.CanCheck {
		t.Fatalf("moved target check = %+v", check)
	}
	if _, _, err := s.StartCheck(ctx, "usb", digest, "key-5"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("moved target start = %v", err)
	}
}

func TestCheckNeedsASavedCopyAndReportsUnsupportedOrUnavailable(t *testing.T) {
	s, backend, digest, _ := checkFixture(t)
	ctx := context.Background()
	backend.drillReady = DrillPreview{Eligible: false, PlanID: "plan-1", TargetID: "target-apps", DestinationID: "usb",
		Reason: "no successful backup snapshot exists for this target and destination"}
	check := s.Check(ctx, "usb")
	if check.Status != "no_copy" || check.Saved || check.CanCheck || check.Reason == "" {
		t.Fatalf("no copy check = %+v", check)
	}
	if _, _, err := s.StartCheck(ctx, "usb", digest, "key-none"); !errors.Is(err, ErrNotSaved) || backend.drilled != 0 {
		t.Fatalf("start with no copy = %v, drills %d", err, backend.drilled)
	}
	backend.statusErr = ErrUnsupported
	if check := s.Check(ctx, "usb"); check.Status != "unsupported" || check.Available {
		t.Fatalf("unsupported = %+v", check)
	}
	backend.statusErr = errors.New("silent")
	if check := s.Check(ctx, "usb"); check.Status != "unavailable" || check.Available {
		t.Fatalf("unavailable = %+v", check)
	}
	s.Backend = nil
	if check := s.Check(ctx, "usb"); check.Status != "unavailable" {
		t.Fatalf("no backend = %+v", check)
	}
	if _, _, err := s.StartCheck(ctx, "usb", digest, "key"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("no backend start = %v", err)
	}
}

func TestCheckRefusesAnAnswerAboutSomethingElse(t *testing.T) {
	s, backend, digest, _ := checkFixture(t)
	ctx := context.Background()
	backend.drillReady.PlanID = "other-plan"
	if check := s.Check(ctx, "usb"); check.Status != "stale" || check.CanCheck {
		t.Fatalf("stale preview = %+v", check)
	}
	if _, _, err := s.StartCheck(ctx, "usb", digest, "key"); !errors.Is(err, ErrStale) || backend.drilled != 0 {
		t.Fatalf("stale preview start = %v, drills %d", err, backend.drilled)
	}
	backend.drillReady.PlanID = "plan-1"
	backend.drillPrevErr = ErrUnsupported
	if check := s.Check(ctx, "usb"); check.Status != "unsupported" {
		t.Fatalf("unsupported preview = %+v", check)
	}
	if _, _, err := s.StartCheck(ctx, "usb", digest, "key"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("unsupported preview start = %v", err)
	}
}
