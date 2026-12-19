package sourceintake

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/machineactivity"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
)

var activityNow = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func activityStore(t *testing.T) (*Store, *sql.DB, *schedule.Fake) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:activity-"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	clock := schedule.NewFake(activityNow)
	return NewStore(db, clock), db, clock
}

func minutesFrom(base time.Time, minutes int) *time.Time {
	t := base.Add(time.Duration(minutes) * time.Minute)
	return &t
}

// observation is a training job planned for 13:00-14:30 today.
func observation(state machineactivity.State, sequence int64) machineactivity.Activity {
	a := machineactivity.Activity{SchemaVersion: machineactivity.SchemaVersion, JobID: "job-7", ObjectType: "image_job",
		Title: "Upscale the December album", Facts: machineactivity.Facts{Category: machineactivity.CategoryGeneration, State: state,
			PlannedStart: minutesFrom(activityNow, 60), PlannedEnd: minutesFrom(activityNow, 150)},
		OwnerRoute: "/jobs/job-7", Sequence: sequence, ObservedAt: activityNow}
	switch state {
	case machineactivity.StateRunning:
		a.ActualStart = minutesFrom(activityNow, 62)
	case machineactivity.StateDone, machineactivity.StateFailed:
		a.ActualStart, a.ActualEnd = minutesFrom(activityNow, 62), minutesFrom(activityNow, 140)
	}
	return a
}

func deliverObservation(t *testing.T, s *Store, a machineactivity.Activity) (Entry, error) {
	t.Helper()
	delivery, err := ActivityDelivery(ImageToolsSource, "evt-"+string(a.State), a)
	if err != nil {
		t.Fatal(err)
	}
	return s.Deliver(context.Background(), delivery)
}

func TestActivityIsRegisteredAsLiveFYISources(t *testing.T) {
	sources := ActivitySources()
	if len(sources) == 0 {
		t.Fatal("no activity sources are registered")
	}
	for _, capability := range sources {
		if !capability.Live || capability.Activity.EventType != machineactivity.EventType(capability.ID) {
			t.Fatalf("%s: live=%v event=%q", capability.ID, capability.Live, capability.Activity.EventType)
		}
		for _, objectType := range capability.Activity.ObjectTypes {
			if !isActivity(Reference{AppID: capability.ID, ObjectType: objectType}) {
				t.Fatalf("%s/%s is not routed as activity", capability.ID, objectType)
			}
		}
	}
	// A reservable object type is never treated as activity.
	if isActivity(Reference{AppID: AgentManagerSource, ObjectType: "run_review"}) || isActivity(Reference{AppID: ImageToolsSource, ObjectType: "run_review"}) {
		t.Fatal("review work became FYI")
	}
}

func TestActivityValidationKeepsFYIOutOfScheduling(t *testing.T) {
	valid, err := ActivityDelivery(ImageToolsSource, "evt-1", observation(machineactivity.StateQueued, 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDelivery(valid, activityNow); err != nil {
		t.Fatal(err)
	}
	minutes := 30
	cases := map[string]func(*Delivery){
		"human kind":        func(d *Delivery) { d.Intent.Kind = KindHumanWork },
		"attention":         func(d *Delivery) { d.Intent.Attention = "exclusive" },
		"effort":            func(d *Delivery) { d.Intent.Effort = &Effort{Basis: "source", Remaining: Remaining{Central: &minutes}} },
		"timing":            func(d *Delivery) { d.Intent.Timing = &Timing{Zone: "UTC"} },
		"constraints":       func(d *Delivery) { d.Intent.Constraints = &Constraints{Version: "v1"} },
		"occurrence":        func(d *Delivery) { d.Intent.Source.OccurrenceKey = "again" },
		"future":            func(d *Delivery) { d.Intent.ObservedAt = minutesFrom(activityNow, 10) },
		"facts":             func(d *Delivery) { d.Intent.Activity = nil },
		"bad facts":         func(d *Delivery) { d.Intent.Activity.State = "paused" },
		"external route":    func(d *Delivery) { d.Intent.OwnerRoute = "https://example.com" },
		"unregistered type": func(d *Delivery) { d.Intent.Source.ObjectType = "meal_prep" },
	}
	for name, mutate := range cases {
		delivery := valid
		intent := valid.Intent
		facts := *valid.Intent.Activity
		intent.Activity = &facts
		delivery.Intent = intent
		mutate(&delivery)
		var invalid Invalid
		if err := ValidateDelivery(delivery, activityNow); !errors.As(err, &invalid) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	// Human work may not smuggle activity facts.
	human := valid
	human.Intent.Source = Reference{AppID: AgentManagerSource, ObjectType: "run_review", ObjectID: "r", SourceRevision: "r1", Sequence: 1}
	var invalid Invalid
	if err := ValidateDelivery(human, activityNow); !errors.As(err, &invalid) {
		t.Fatalf("activity facts on review work: %v", err)
	}
}

func TestActivityDeliveryFollowsTheSourceSequence(t *testing.T) {
	s, db, _ := activityStore(t)
	ctx := context.Background()
	queued, err := deliverObservation(t, s, observation(machineactivity.StateQueued, 10))
	if err != nil {
		t.Fatal(err)
	}
	if queued.State != ActivityState || queued.WorkItemID != "" || queued.AllocationID != "" {
		t.Fatalf("queued entry = %+v", queued)
	}
	// Replays are no-ops; a different payload at the same sequence conflicts.
	if again, err := deliverObservation(t, s, observation(machineactivity.StateQueued, 10)); err != nil || again.ID != queued.ID {
		t.Fatalf("replay = %+v, %v", again, err)
	}
	if _, err := deliverObservation(t, s, observation(machineactivity.StateRunning, 10)); !errors.Is(err, ErrConflict) {
		t.Fatalf("same-sequence change err = %v", err)
	}
	running, err := deliverObservation(t, s, observation(machineactivity.StateRunning, 20))
	if err != nil || running.ID != queued.ID || running.Intent.Activity.State != machineactivity.StateRunning {
		t.Fatalf("running = %+v, %v", running, err)
	}
	// A late older observation never rewinds the job.
	stale, err := deliverObservation(t, s, observation(machineactivity.StateQueued, 15))
	if err != nil || stale.Intent.Activity.State != machineactivity.StateRunning {
		t.Fatalf("stale = %+v, %v", stale, err)
	}
	done, err := deliverObservation(t, s, observation(machineactivity.StateDone, 30))
	if err != nil || done.Intent.Activity.State != machineactivity.StateDone {
		t.Fatalf("done = %+v, %v", done, err)
	}
	// Activity never becomes a scheduling intent, Work item or allocation.
	for _, table := range []string{"scheduling_source_intents", "scheduling_source_deliveries"} {
		var n int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s rows = %d, %v", table, n, err)
		}
	}
}

func TestActivityReadWindowWatchAndFinishedHook(t *testing.T) {
	s, db, clock := activityStore(t)
	ctx := context.Background()
	day := activityNow.Truncate(24 * time.Hour)
	running, err := deliverObservation(t, s, observation(machineactivity.StateRunning, 1))
	if err != nil {
		t.Fatal(err)
	}
	items, err := s.ListActivities(ctx, day, day.Add(24*time.Hour))
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %v, %v", items, err)
	}
	item := items[0]
	if item.SourceName != "Image Tools" || item.Title != "Upscale the December album" || item.OwnerRoute != "/jobs/job-7" ||
		!item.Start.Equal(*minutesFrom(activityNow, 62)) || !item.End.Equal(*minutesFrom(activityNow, 150)) || item.NotifyWhenDone {
		t.Fatalf("item = %+v", item)
	}
	// Outside the window, nothing.
	if items, err := s.ListActivities(ctx, day.Add(24*time.Hour), day.Add(48*time.Hour)); err != nil || len(items) != 0 {
		t.Fatalf("tomorrow = %v, %v", items, err)
	}

	watched, err := s.WatchActivity(ctx, running.ID, ActivityWatch{NotifyWhenDone: true})
	if err != nil || !watched.NotifyWhenDone {
		t.Fatalf("watch = %+v, %v", watched, err)
	}
	if _, err := s.WatchActivity(ctx, "missing", ActivityWatch{NotifyWhenDone: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing watch err = %v", err)
	}
	if finished, err := FinishedActivities(ctx, db, clock.Now()); err != nil || len(finished) != 0 {
		t.Fatalf("finished while running = %v, %v", finished, err)
	}
	// The choice survives the source's next observation.
	if _, err := deliverObservation(t, s, observation(machineactivity.StateDone, 2)); err != nil {
		t.Fatal(err)
	}
	clock.Advance(141 * time.Minute)
	finished, err := FinishedActivities(ctx, db, clock.Now())
	if err != nil || len(finished) != 1 || finished[0].ID != running.ID || finished[0].State != machineactivity.StateDone ||
		!finished[0].EndedAt.Equal(*minutesFrom(activityNow, 140)) {
		t.Fatalf("finished = %+v, %v", finished, err)
	}
	clock.Advance(3 * time.Hour)
	if finished, err := FinishedActivities(ctx, db, clock.Now()); err != nil || len(finished) != 0 {
		t.Fatalf("expired notice = %v, %v", finished, err)
	}

	// A tombstone hides the job; retention later deletes it.
	tombstone := Delivery{CommandKey: "evt-gone", Intent: Intent{SchemaVersion: 1, Removed: true,
		Source: Reference{AppID: ImageToolsSource, ObjectType: "image_job", ObjectID: "job-7", SourceRevision: "seq-3", Sequence: 3}}}
	if _, err := s.Deliver(ctx, tombstone); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetActivity(ctx, running.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("withdrawn get err = %v", err)
	}
	clock.Advance(ActivityRetention + time.Hour)
	other := observation(machineactivity.StateQueued, 1)
	other.JobID, other.ObservedAt = "job-8", clock.Now()
	other.PlannedStart, other.PlannedEnd = minutesFrom(clock.Now(), 10), minutesFrom(clock.Now(), 20)
	if _, err := deliverObservation(t, s, other); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM source_activity`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("retained rows = %d, %v", rows, err)
	}
}

func TestOpenEndedRunningActivityExtendsToNow(t *testing.T) {
	s, _, clock := activityStore(t)
	ctx := context.Background()
	a := observation(machineactivity.StateRunning, 1)
	a.PlannedStart, a.PlannedEnd = nil, nil
	if _, err := deliverObservation(t, s, a); err != nil {
		t.Fatal(err)
	}
	clock.Advance(26 * time.Hour)
	tomorrow := activityNow.Truncate(24 * time.Hour).Add(24 * time.Hour)
	items, err := s.ListActivities(ctx, tomorrow, tomorrow.Add(24*time.Hour))
	if err != nil || len(items) != 1 || !items[0].End.Equal(clock.Now().UTC()) {
		t.Fatalf("items = %+v, %v", items, err)
	}
}
