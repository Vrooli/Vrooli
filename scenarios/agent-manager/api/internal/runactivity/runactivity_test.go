package runactivity

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/machineactivity"
	_ "modernc.org/sqlite"
)

type recorder struct {
	mu   sync.Mutex
	sent []machineactivity.Activity
}

func (r *recorder) Publish(a machineactivity.Activity) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, a)
}

var now = time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)

func runsDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:runactivity-"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	// The columns the reporter reads, with the production defaults.
	if _, err := db.Exec(`CREATE TABLE runs (id TEXT PRIMARY KEY, label TEXT NOT NULL DEFAULT '', workload_kind TEXT NOT NULL DEFAULT 'adhoc',
		workload_key TEXT DEFAULT '', status TEXT DEFAULT 'pending', created_at TEXT DEFAULT (datetime('now')),
		started_at TEXT, ended_at TEXT, updated_at TEXT DEFAULT (datetime('now')));
		CREATE INDEX idx_runs_created_at ON runs(created_at); CREATE INDEX idx_runs_status ON runs(status);`); err != nil {
		t.Fatal(err)
	}
	return db
}

func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func reporter(db *sql.DB, clock *time.Time) (*Reporter, *recorder) {
	sent := &recorder{}
	r := NewReporter(db, sent)
	r.Now = func() time.Time { return *clock }
	r.Logf = nil
	return r, sent
}

func TestScheduledBatchIsReportedThroughItsLifecycle(t *testing.T) {
	db := runsDB(t)
	clock := now
	r, sent := reporter(db, &clock)
	ctx := context.Background()
	exec(t, db, `INSERT INTO runs(id,label,workload_kind,workload_key,status,created_at,updated_at) VALUES
		('run-1','Research Desk batch','scheduled','research:batch-7','pending','2026-12-18T12:59:00Z','2026-12-18T12:59:00Z'),
		('chat-1','Interactive chat','interactive','','running','2026-12-18T12:00:00Z','2026-12-18T12:00:00Z'),
		('old-1','Old batch','scheduled','k','complete','2026-12-01 10:00:00','2026-12-01 11:00:00')`)
	if err := r.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	// A heartbeat moves updated_at but not the visible facts.
	exec(t, db, `UPDATE runs SET updated_at='2026-12-18T12:59:30Z' WHERE id='run-1'`)
	if err := r.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `UPDATE runs SET status='running',started_at='2026-12-18 13:00:02.5',updated_at='2026-12-18T13:00:03Z' WHERE id='run-1'`)
	if err := r.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `UPDATE runs SET status='complete',ended_at='2026-12-18 13:41:00',updated_at='2026-12-18T13:41:01Z' WHERE id='run-1'`)
	if err := r.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sent.sent) != 3 {
		t.Fatalf("sent %d: %+v", len(sent.sent), sent.sent)
	}
	var last int64
	for i, a := range sent.sent {
		if err := a.Validate(); err != nil {
			t.Fatalf("%d invalid: %v", i, err)
		}
		if a.JobID != "run-1" || a.ObjectType != ObjectType || a.Title != "Research Desk batch" || a.OwnerRoute != "/runs/run-1" || a.Category != machineactivity.CategoryAgentBatch {
			t.Fatalf("identity %+v", a)
		}
		if a.Sequence <= last {
			t.Fatalf("sequence not increasing at %d", i)
		}
		last = a.Sequence
	}
	queued, running, done := sent.sent[0], sent.sent[1], sent.sent[2]
	if queued.State != machineactivity.StateQueued || queued.ActualStart != nil {
		t.Fatalf("queued %+v", queued)
	}
	if running.State != machineactivity.StateRunning || !running.ActualStart.Equal(time.Date(2026, 12, 18, 13, 0, 2, 5e8, time.UTC)) {
		t.Fatalf("running %+v", running)
	}
	if done.State != machineactivity.StateDone || !done.ActualEnd.Equal(time.Date(2026, 12, 18, 13, 41, 0, 0, time.UTC)) {
		t.Fatalf("done %+v", done)
	}
}

func TestImportedAndUnusualRunsMapSafely(t *testing.T) {
	observed := now
	imported, ok := Activity(Run{ID: "imp", WorkloadKey: "steward:improve", Status: "complete",
		CreatedAt: "2026-12-18T13:07:06Z", StartedAt: "2026-12-18 13:06:22.515", EndedAt: "2026-12-18 13:28:26"}, 1, observed)
	if !ok || imported.Title != "Agent batch steward:improve" || !imported.PlannedStart.Equal(*imported.ActualStart) {
		t.Fatalf("imported %+v", imported)
	}
	for status, want := range map[string]machineactivity.State{
		"parked": machineactivity.StateRunning, "needs_review": machineactivity.StateDone, "cancelled": machineactivity.StateCanceled, "unknown": machineactivity.StateFailed, "failed": machineactivity.StateFailed,
	} {
		a, ok := Activity(Run{ID: "r", Label: "Batch", Status: status, CreatedAt: "2026-12-18T12:00:00Z", StartedAt: "2026-12-18T12:01:00Z"}, 1, observed)
		if !ok || a.State != want {
			t.Fatalf("%s -> %s", status, a.State)
		}
		if err := a.Validate(); err != nil {
			t.Fatalf("%s: %v", status, err)
		}
	}
	if _, ok := Activity(Run{ID: "x", Status: "running"}, 1, observed); ok {
		t.Fatal("a run with no times was mapped")
	}
}

type downEvents struct{}

func (downEvents) PublishDomainEvent(context.Context, eventbus.DomainEvent) error {
	return errors.New("vrooli-events is down")
}

func TestBusOutageNeverBlocksTheSync(t *testing.T) {
	db := runsDB(t)
	exec(t, db, `INSERT INTO runs(id,label,workload_kind,status,created_at,updated_at) VALUES ('run-2','Batch','scheduled','running','2026-12-18T12:00:00Z','2026-12-18T12:00:00Z')`)
	publisher := &machineactivity.Publisher{Source: Source, Events: downEvents{}, Timeout: time.Second, Logf: t.Logf}
	clock := now
	r := NewReporter(db, publisher)
	r.Now = func() time.Time { return clock }
	done := make(chan error, 1)
	go func() { done <- r.Sync(context.Background()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("sync blocked on the bus")
	}
	publisher.Wait()
}
