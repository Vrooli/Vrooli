package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"image-tools/internal/access"
)

func TestReadJobsScopedInMemoryAndOnDisk(t *testing.T) {
	a, b := access.WithOwner(t.Context(), "a"), access.WithOwner(t.Context(), "b")
	db := newJobsDB(t)
	done := make(chan struct{})
	m := New(db, Config{Runner: func(ctx context.Context, j Job, emit func(int, string)) (Result, error) {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-done:
		}
		return Result{Ref: access.Owner(ctx)}, nil
	}})
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	spec := Spec{Operation: "example", Lane: LaneCPU, ClientOperationID: "same", RequestFingerprint: "input"}
	first, err := m.Submit(a, spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(b, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign Get = %v", err)
	}
	if _, err := m.GetByClientOperation(b, "same"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign GetByClientOperation = %v", err)
	}
	if _, _, err := m.Subscribe(b, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign Subscribe = %v", err)
	}
	if err := m.Cancel(b, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign Cancel = %v", err)
	}
	short, cancel := context.WithTimeout(b, time.Second)
	defer cancel()
	if _, err := m.Wait(short, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign Wait = %v", err)
	}
	second, err := m.Submit(b, spec)
	if err != nil || first.ID == second.ID {
		t.Fatalf("another person's retry key matched: %#v %v", second, err)
	}
	close(done)
	for i, ctx := range []context.Context{a, b} {
		id := []string{first.ID, second.ID}[i]
		job, err := m.Wait(ctx, id)
		if err != nil || job.ResultRef != access.Owner(ctx) {
			t.Fatalf("runner owner lost: %#v err %v", job, err)
		}
		page, cursor, err := m.ListPage(ctx, 1, "")
		if err != nil || cursor != "" || len(page) != 1 || page[0].ID != id {
			t.Fatalf("page = %#v %q %v", page, cursor, err)
		}
		list, err := m.List(ctx, 10)
		if err != nil || len(list) != 1 || list[0].ID != id {
			t.Fatalf("list = %#v %v", list, err)
		}
	}
	m.Close()
	fresh := New(db, Config{})
	if _, err := fresh.Get(b, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign persisted Get = %v", err)
	}
	if job, err := fresh.Get(a, first.ID); err != nil || job.ID != first.ID {
		t.Fatalf("owner could not read own persisted job: %#v %v", job, err)
	}
}

func TestOwnerSurvivesRestartAndInlineRecord(t *testing.T) {
	ctx := access.WithCaller(access.WithOwner(t.Context(), "shared-owner"), access.Actor{Kind: "app", App: "example"})
	db := newJobsDB(t)
	st := newStore(db)
	job := Job{ID: "resumed", Operation: "example", Lane: LaneCPU, State: StateQueued, CreatedAt: time.Now()}
	if err := st.insert(ctx, job); err != nil {
		t.Fatal(err)
	}
	m := New(db, Config{Resumable: always, Runner: func(run context.Context, j Job, _ func(int, string)) (Result, error) {
		if access.Caller(run) != access.Caller(ctx) || access.Owner(run) != access.Owner(ctx) {
			return Result{}, errors.New("wrong runner context")
		}
		return Result{Ref: "out/product"}, nil
	}})
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if got, err := m.Wait(ctx, job.ID); err != nil || got.State != StateSucceeded {
		t.Fatalf("resumed: %#v %v", got, err)
	}
	record, err := m.RecordContext(ctx, Spec{Operation: "test", Meta: map[string]string{"decision_id": "fixture"}}, "out/product", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(t.Context(), record.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign record Get = %v", err)
	}
	if got, err := m.Get(ctx, record.ID); err != nil || got.Owner != access.Owner(ctx) || got.Meta["decision_id"] != "fixture" || got.Caller != access.Caller(ctx) {
		t.Fatalf("record: %#v %v", got, err)
	}
}

func TestPrePartitionJobsRemainAtHome(t *testing.T) {
	db := newJobsDB(t)
	for _, stmt := range []string{
		"ALTER TABLE jobs DROP COLUMN owner_key", "ALTER TABLE jobs DROP COLUMN actor_kind", "ALTER TABLE jobs DROP COLUMN caller_app",
		"CREATE UNIQUE INDEX idx_jobs_client_operation ON jobs(client_operation_id) WHERE client_operation_id <> ''",
		"INSERT INTO jobs(id,operation,lane,state,client_operation_id,created_at) VALUES ('old','example','cpu','succeeded','reused','2026-01-02T15:04:05Z')",
	} {
		if _, err := db.ExecContext(t.Context(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	st := newStore(db)
	if err := st.migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, err := st.get(t.Context(), "old"); err != nil || got.Owner != access.LocalOwner {
		t.Fatalf("lost home job %#v %v", got, err)
	}
	other := access.WithOwner(t.Context(), "shared-owner")
	if _, err := st.get(other, "old"); err == nil {
		t.Fatal("shared owner read old home job")
	}
	if err := st.insert(other, Job{ID: "new", Operation: "example", State: StateQueued, Lane: LaneCPU, ClientOperationID: "reused", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

func TestDurableCompletionReleasesWorkAndReplaysFinalState(t *testing.T) {
	owner := access.WithOwner(t.Context(), "owner")
	other := access.WithOwner(t.Context(), "other")
	finished := make(chan Job, 1)
	m := startManager(t, Config{Runner: noWork, OnComplete: func(j Job) { finished <- j }})
	job, err := m.SubmitTask(owner, Spec{Operation: "resize", Payload: []byte("image")}, func(context.Context, Job, func(int, string)) (Result, error) {
		return Result{Ref: "out/one.png"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("job did not complete")
	}
	if _, present := m.ownedEntry(owner, job.ID); present {
		t.Fatal("terminal work and captured task still held by scheduler")
	}
	if err := m.Cancel(owner, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Subscribe(other, job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign replay: %v", err)
	}
	if err := m.Cancel(other, job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign cancel: %v", err)
	}
	events, unsubscribe, err := m.Subscribe(owner, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	if event, ok := <-events; !ok || event.JobID != job.ID || event.State != StateSucceeded {
		t.Fatalf("event %#v", event)
	}
	if _, ok := <-events; ok {
		t.Fatal("replay must be closed after one event")
	}
	if done, err := m.Wait(owner, job.ID); err != nil || done.ResultRef != "out/one.png" {
		t.Fatalf("lost final result: %+v %v", done, err)
	}
}
