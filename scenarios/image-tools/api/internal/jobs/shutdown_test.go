package jobs

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

func noWork(context.Context, Job, func(int, string)) (Result, error) {
	return Result{}, nil
}

func TestClosedQueueCannotAcceptASecondLifetime(t *testing.T) {
	m := startManager(t, Config{Runner: noWork})
	m.Close()
	if err := m.Start(t.Context()); err == nil {
		t.Fatal("Start accepted a terminal queue that no longer runs work")
	}
	if _, err := m.Submit(t.Context(), Spec{Operation: "resize"}); err != ErrNotStarted {
		t.Fatalf("submit after close: %v", err)
	}
}

type heldInsert struct {
	SQLExecutor
	entered, release chan struct{}
}

func (db heldInsert) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if query == insertJobSQL {
		close(db.entered)
		<-db.release
	}
	return db.SQLExecutor.ExecContext(ctx, query, args...)
}

func TestCloseJoinsAnAcceptedReceipt(t *testing.T) {
	db := heldInsert{newJobsDB(t), make(chan struct{}), make(chan struct{})}
	m := New(db, Config{Runner: noWork})
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	recorded := make(chan error, 1)
	go func() {
		_, err := m.RecordContext(t.Context(), Spec{Operation: "resize"}, "out/a.png", nil)
		recorded <- err
	}()
	<-db.entered
	closed := make(chan struct{})
	go func() { m.Close(); close(closed) }()
	<-m.baseCtx.Done()
	select {
	case <-closed:
		t.Error("shutdown returned with a receipt still writing into the catalog")
	case <-time.After(50 * time.Millisecond):
	}
	close(db.release)
	if err := <-recorded; err != nil {
		t.Fatal(err)
	}
	<-closed
}

func TestCompletedReceiptMatchesActivityAndDurableRecord(t *testing.T) {
	var event Job
	m := startManager(t, Config{Runner: noWork, OnChange: func(j Job) { event = j }})
	job, err := m.RecordContext(t.Context(), Spec{Operation: "resize", Priority: PriorityInteractive}, "out/a.png", nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := m.Get(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if event.ID != job.ID || event.State != StateSucceeded || job.Priority != PriorityInteractive || saved.Priority != job.Priority {
		t.Fatalf("receipt %q %q, event %q %q, stored priority %q", job.ID, job.Priority, event.ID, event.State, saved.Priority)
	}
}
