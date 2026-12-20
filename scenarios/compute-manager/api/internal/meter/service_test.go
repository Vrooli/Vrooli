package meter

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"compute-manager/internal/store"
	_ "modernc.org/sqlite"
)

type fakeCredits struct{ called bool }

func (f *fakeCredits) ReserveComputeMinutes(context.Context, string, string, int64, time.Duration) (Reservation, error) {
	f.called = true
	return Reservation{}, ErrInsufficientCredits
}

func TestCheckCeilingUsesHeldReservations(t *testing.T) { // [REQ:COMPUTEM-P1-002]
	db, err := sql.Open("sqlite", "file:meter-ceiling?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(store.Schema() + `INSERT INTO instance_intents (id,idempotency_key,requested_by,provider,created_at) VALUES ('intent-1','key','owner','fixture','2026-09-04T00:00:00Z'); INSERT INTO reservations(id,intent_id,meter_key,state,held_at,quantity) VALUES ('reservation-1','intent-1','compute_minutes','held','2026-09-04T00:00:00Z',50);`)
	if err != nil {
		t.Fatal(err)
	}
	svc := Service{DB: db, TenantCeilingMinutes: 60}
	if err := svc.CheckCeiling(context.Background(), "owner", 11); !errors.Is(err, ErrCeilingExceeded) {
		t.Fatalf("error = %v, want ceiling exceeded", err)
	}
	if err := svc.CheckCeiling(context.Background(), "owner", 9); err != nil {
		t.Fatalf("under-ceiling request = %v", err)
	}
}

func TestAcquireCeilingHoldSerializesConcurrentProcesses(t *testing.T) { // [REQ:COMPUTEM-P1-002]
	dsn := "file:" + filepath.Join(t.TempDir(), "ceiling.db") + "?_pragma=busy_timeout(5000)"
	open := func() Service {
		t.Helper()
		db, err := sql.Open("sqlite", dsn)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { db.Close() })
		if _, err := db.Exec(store.Schema()); err != nil {
			t.Fatal(err)
		}
		return Service{DB: db, TenantCeilingMinutes: 60, Now: func() time.Time { return time.Date(2026, 9, 4, 3, 0, 0, 0, time.UTC) }}
	}
	a, b := open(), open()
	if _, err := a.DB.Exec(`
 INSERT INTO instance_intents(id,idempotency_key,requested_by,provider,created_at) VALUES('prior','key','tenant','fixture','2026-09-04T00:00:00Z');
 INSERT INTO reservations(id,intent_id,meter_key,state,held_at,quantity) VALUES('existing','prior','compute_minutes','held','2026-09-04T00:00:00Z',20)`); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	type result struct {
		id  string
		err error
	}
	results := make(chan result, 2)
	for _, svc := range []Service{a, b} {
		go func() {
			<-start
			id, err := svc.AcquireCeilingHold(context.Background(), "tenant", 40, time.Hour)
			results <- result{id: id, err: err}
		}()
	}
	close(start)
	first, second := <-results, <-results
	if (first.err == nil) == (second.err == nil) {
		t.Fatalf("concurrent results = %v, %v; want exactly one ceiling hold", first.err, second.err)
	}
	if !errors.Is(first.err, ErrCeilingExceeded) && !errors.Is(second.err, ErrCeilingExceeded) {
		t.Fatalf("expected a ceiling refusal, got %v, %v", first.err, second.err)
	}
	winner, loser := first, second
	if winner.err != nil {
		winner, loser = loser, winner
	}
	var limit *CeilingError
	if !errors.As(loser.err, &limit) || limit.Used != 60 || limit.Requested != 40 || limit.Limit != 60 {
		t.Fatalf("incorrect usage on refusal: %v", loser.err)
	}
	if err := b.ReleaseCeilingHold(context.Background(), winner.id); err != nil {
		t.Fatal(err)
	}
	if used, err := CeilingUsage(context.Background(), a.DB, "tenant", a.now()); err != nil || used != 20 {
		t.Fatalf("after release %d: %v", used, err)
	}
}
func (*fakeCredits) RefreshReservation(context.Context, string, Reservation, int64, time.Duration) (Reservation, error) {
	panic("unexpected refresh")
}
func (*fakeCredits) ReleaseReservation(context.Context, string) error           { return nil }
func (*fakeCredits) FinalizeReservation(context.Context, string, float64) error { return nil }

func TestReserveReturnsTypedRefusal(t *testing.T) { // [REQ:COMPUTEM-P0-006]
	f := &fakeCredits{}
	_, err := (Service{Credits: f}).Reserve(context.Background(), "owner", "intent-id", 60, time.Hour)
	if !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("error = %v, want insufficient credits", err)
	}
	if !f.called {
		t.Fatal("reservation service was not called")
	}
}

func TestHoldTransferValidatesOwnerExpiryAndRollsBack(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(store.Schema() + `
 INSERT INTO instance_intents (id,idempotency_key,requested_by,provider,created_at) VALUES
 ('one','key','owner','fixture','2026-09-04T00:00:00Z'),('two','other','other','fixture','2026-09-04T00:00:00Z');
 INSERT INTO reservations(id,intent_id,meter_key,state,held_at,quantity) VALUES ('exists','two','compute_minutes','held','2026-09-04T00:00:00Z',50);`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 4, 3, 0, 0, 0, time.UTC)
	svc := Service{DB: db, TenantCeilingMinutes: 60, Now: func() time.Time { return now }}
	check := func(want int64) {
		t.Helper()
		used, err := CeilingUsage(ctx, db, "owner", now)
		if err != nil || used != want {
			t.Fatalf("used=%d want=%d err=%v", used, want, err)
		}
	}
	id, err := svc.AcquireCeilingHold(ctx, "owner", 49.1, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	check(50)
	if err := svc.CheckCeiling(ctx, "owner", 10.1); !errors.Is(err, ErrCeilingExceeded) {
		t.Fatalf("fractional overflow accepted: %v", err)
	}
	for _, tc := range []struct {
		intent, receipt string
		qty             int64
	}{{"two", "wrong-owner", 50}, {"one", "wrong-quantity", 40}, {"one", "exists", 50}} {
		if err := svc.RecordReservation(ctx, id, tc.intent, Reservation{ID: tc.receipt, ExpiresAt: now.Add(time.Hour)}, tc.qty, now); err == nil {
			t.Fatalf("bad transfer accepted %+v", tc)
		}
		check(50)
	}
	now = now.Add(time.Minute)
	if err := svc.RecordReservation(ctx, id, "one", Reservation{ID: "late", ExpiresAt: now.Add(time.Hour)}, 50, now); err == nil {
		t.Fatal("expired admission revived")
	}
	check(0)
	id, err = svc.AcquireCeilingHold(ctx, "owner", 60, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordReservation(ctx, id, "one", Reservation{ID: "fresh", ExpiresAt: now.Add(time.Hour)}, 60, now); err != nil {
		t.Fatal(err)
	}
	check(60)
	now = now.Add(time.Hour)
	check(60)
}
