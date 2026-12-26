package expiry

import (
	"compute-manager/internal/instance"
	"compute-manager/internal/store"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/provider"
	_ "modernc.org/sqlite"
)

func TestSweeperDestroysExpiredInstanceAndSettlesReservation(t *testing.T) { // [REQ:COMPUTEM-P0-004] [REQ:COMPUTEM-P0-006]
	db, err := sql.Open("sqlite", "file:expiry-sweeper?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(store.Schema() + `INSERT INTO instances(id,provider,provider_instance_id,state,expires_at,reservation_id,created_at,destroyed_at) VALUES ('i1','fake','fake-1','running','2026-09-03T00:30:00Z','res-1','2026-09-03T00:00:00Z','')`)
	if err != nil {
		t.Fatal(err)
	}
	fake := &provider.Fake{Instances: map[string]provider.Instance{"fake-1": {ID: "fake-1"}}}
	var settledID string
	var settledAmount float64
	s := Sweeper{DB: db, Provider: fake, Now: func() time.Time { return time.Date(2026, 9, 3, 1, 0, 0, 0, time.UTC) }, Finalize: func(_ context.Context, id string, amount float64) error {
		settledID, settledAmount = id, amount
		return nil
	}}
	if err := s.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.DestroyCalls != 1 || settledID != "res-1" || settledAmount != 60 {
		t.Fatalf("destroy/settle = %d/%s/%v, want 1/res-1/60", fake.DestroyCalls, settledID, settledAmount)
	}
	var state string
	if err := db.QueryRow(`SELECT state FROM instances WHERE id='i1'`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "destroyed" {
		t.Fatalf("state = %s, want destroyed", state)
	}
}

type delayed struct {
	*provider.Fake
	attempts int
}

func (d *delayed) Destroy(ctx context.Context, id string) error {
	d.attempts++
	if id == "visible" {
		return nil
	}
	return d.Fake.Destroy(ctx, id)
}

func TestExpiryClaimsSurviveAmbiguityAndSettlementFailure(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(store.Schema() + `INSERT INTO instances(id,provider,provider_instance_id,state,expires_at,reservation_id,created_at) VALUES
 ('a','fake','visible','INSTANCE_STATE_RUNNING','2026-09-03T01:00:00Z','open','2026-09-03T00:00:00Z'),
 ('b','fake','gone','running','2026-09-03T01:00:00Z','unpaid','2026-09-03T00:00:00Z'),
 ('c','other','gone','running','2026-09-03T01:00:00Z','foreign','2026-09-03T00:00:00Z'),
 ('d','fake','future','running','2026-09-03T01:00:00.2Z','future','2026-09-03T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	p := &delayed{Fake: &provider.Fake{Instances: map[string]provider.Instance{"visible": {ID: "visible"}, "gone": {ID: "gone"}}}}
	settlements := 0
	s := Sweeper{DB: db, Provider: p, Now: func() time.Time { return time.Date(2026, 9, 3, 1, 0, 0, 100000000, time.UTC) }, Finalize: func(_ context.Context, id string, _ float64) error {
		settlements++
		if id != "unpaid" {
			t.Fatalf("wrong reservation %s", id)
		}
		return context.DeadlineExceeded
	}}
	ctx := context.Background()
	if s.Run(ctx) == nil {
		t.Fatal("unresolved expiry was silent")
	}
	if err := s.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if p.attempts != 2 || settlements != 1 {
		t.Fatalf("attempts=%d settlements=%d", p.attempts, settlements)
	}
	for id, want := range map[string]string{"a": "unknown/ambiguous", "b": "destroyed/failed", "c": "running/", "d": "running/"} {
		var got string
		if err := db.QueryRow(`SELECT i.state||'/'||coalesce(r.state,'') FROM instances i LEFT JOIN release_operations r ON i.id=r.instance_id WHERE i.id=?`, id).Scan(&got); err != nil || got != want {
			t.Fatalf("%s: %s want %s err=%v", id, got, want, err)
		}
	}
	if _, _, err := (instance.Repository{DB: db}).BeginRelease(ctx, instance.Release{Key: "manual-after-expiry", InstanceID: "a", Provider: "fake", ProviderInstanceID: "visible", Action: "release", CreatedAt: s.Now()}, ""); err == nil {
		t.Fatal("alternate key permitted a repeat delete")
	}
}

type eventualProvider struct {
	*delayed
	reads  int
	result error
}

func (p *eventualProvider) Describe(_ context.Context, id string) (provider.Instance, error) {
	p.reads++
	return provider.Instance{ID: id}, p.result
}

func TestExpiryRechecksDispatchedReleaseWithoutAnotherDelete(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	exec := func(stmt string) {
		t.Helper()
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	exec(store.Schema() + `
 INSERT INTO instances(id,provider,provider_instance_id,tenant,state,expires_at,reservation_id,created_at)
 VALUES('vm','fake','visible','buyer','running','2026-09-03T01:00:00Z','hold','2026-09-03T00:00:00Z');
 INSERT INTO instance_intents(id,idempotency_key,requested_by,provider,state,instance_id,created_at)
 VALUES('intent','order','buyer','fake','fulfilled','visible','2026-09-03T00:00:00Z');
 INSERT INTO reservations(id,intent_id,instance_id,meter_key,state,held_at,quantity)
 VALUES('hold','intent','vm','compute_minutes','held','2026-09-03T00:00:00Z',60);`)
	p := &eventualProvider{delayed: &delayed{Fake: &provider.Fake{}}}
	now := time.Date(2026, 9, 3, 1, 0, 0, 0, time.UTC)
	settled := 0
	s := Sweeper{DB: db, Provider: p, Now: func() time.Time { return now }, Finalize: func(_ context.Context, id string, minutes float64) error {
		if id != "hold" || minutes != 64 {
			t.Fatalf("unexpected settlement %s %v", id, minutes)
		}
		settled++
		return nil
	}}
	if s.Run(ctx) == nil {
		t.Fatal("missing ambiguous result")
	}
	now = now.Add(time.Minute)
	if err := s.Run(ctx); err == nil || !strings.Contains(err.Error(), "still reports") {
		t.Fatalf("visible rental was not flagged for ongoing charges: %v", err)
	}
	if p.reads != 2 || settled != 0 {
		t.Fatal("visible rental closed or skipped")
	}
	p.result = context.DeadlineExceeded
	now = now.Add(time.Minute)
	if s.Run(ctx) == nil || settled != 0 {
		t.Fatal("timeout is not absence")
	}
	p.result = provider.ErrInstanceNotFound
	exec("UPDATE instance_intents SET requested_by='another'")
	now = now.Add(time.Minute)
	if err := s.Run(ctx); err != nil || p.reads != 3 || settled != 0 {
		t.Fatalf("owner mismatch %v", err)
	}
	exec("UPDATE instance_intents SET requested_by='buyer'")
	now = now.Add(time.Minute)
	for range 2 {
		if err := s.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var state string
	if err := db.QueryRow("SELECT i.state||'/'||op.state FROM instances i JOIN release_operations op ON op.instance_id=i.id").Scan(&state); err != nil || state != "destroyed/released" || settled != 1 || p.reads != 4 || p.attempts != 1 {
		t.Fatalf("state=%s settles=%d reads=%d deletes=%d err=%v", state, settled, p.reads, p.attempts, err)
	}
}

func TestExpiryResumesOnlyUndispatchedClaim(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name       string
		dispatched bool
		deletes    int
	}{
		{"before dispatch", false, 1}, {"after dispatch", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			_, err = db.Exec(store.Schema() + `INSERT INTO instances(id,provider,provider_instance_id,tenant,state,expires_at,reservation_id,created_at,destroyed_at)
             VALUES ('vm','fake','rental','buyer','running','2026-09-03T01:00:00Z','hold','2026-09-03T00:00:00Z','')`)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 9, 3, 1, 0, 0, 0, time.UTC)
			key := fmt.Sprintf("expiry-%x", sha256.Sum256([]byte("vm")))
			claim, first, err := (instance.Repository{DB: db}).BeginExpiry(ctx, instance.Release{Key: key, Owner: "buyer", InstanceID: "vm", Provider: "fake", ProviderInstanceID: "rental", Action: "expire", CreatedAt: now}, now.Format(time.RFC3339Nano), "hold")
			if err != nil || !first || claim.Reason != "" {
				t.Fatal(err)
			}
			if tc.dispatched {
				if _, err = db.Exec("UPDATE release_operations SET reason='awaiting provider readback' WHERE idempotency_key=?", key); err != nil {
					t.Fatal(err)
				}
			}
			cloud := &provider.Fake{Instances: map[string]provider.Instance{"rental": {ID: "rental"}}}
			charges := 0
			for range 2 {
				sweep := Sweeper{DB: db, Provider: cloud, Now: func() time.Time { return now }, Finalize: func(context.Context, string, float64) error { charges++; return nil }}
				if err = sweep.Run(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if cloud.DestroyCalls != tc.deletes || charges != tc.deletes {
				t.Fatalf("%d deletes and %d settlements", cloud.DestroyCalls, charges)
			}
		})
	}
}
