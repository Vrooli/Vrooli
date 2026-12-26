package provision

import (
	"context"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/instance"
	"compute-manager/internal/meter"
)

func TestCreditRefreshRacesReleaseAndOtherWorkers(t *testing.T) {
	ctx := context.Background()
	for _, winner := range []string{"release", "release during refresh", "other worker", "expiry", "refresh"} {
		t.Run(winner, func(t *testing.T) {
			db := renewalLedger(t, "INSTANCE_STATE_RUNNING")
			clock := renewalTime()
			ledger := instance.Repository{DB: db}
			release := instance.Release{Key: "fixture-manual-release", Owner: "owner", InstanceID: "i1", Provider: "fake", ProviderInstanceID: "remote", Action: "release", CreatedAt: clock}
			credits := &renewingCredits{}
			svc := Service{DB: db, Meter: meter.Service{Credits: credits}, Window: time.Hour, Now: func() time.Time { return clock }}
			captured := renewalCandidate{instance: "i1", tenant: "owner", id: "old", intent: "original", amount: 60, expires: "2026-09-04T01:30:00Z"}
			claim := func() {
				if _, ok, err := ledger.BeginRelease(ctx, release, "old"); err != nil || !ok {
					t.Fatalf("release claim: %v", err)
				}
			}
			switch winner {
			case "release":
				claim()
			case "release during refresh":
				credits.onRefresh = claim
			case "other worker":
				if err := svc.RenewReservations(ctx); err != nil {
					t.Fatal(err)
				}
			case "expiry":
				clock = clock.Add(24 * time.Hour)
			}
			if err := svc.renew(ctx, captured); err != nil {
				t.Fatal(err)
			}
			if err := svc.RenewReservations(ctx); err != nil {
				t.Fatal(err)
			}
			want, expiry := "", "2026-09-04T01:30:00Z"
			if winner == "refresh" || winner == "other worker" {
				want = "refresh:old"
				expiry = "2026-09-04T02:00:00Z"
				claim()
			}
			if winner == "release during refresh" {
				want = "refresh:old"
			}
			if got := strings.Join(credits.order, ","); got != want {
				t.Fatalf("credit order %s want %s", got, want)
			}
			var id, origin, deadline string
			if err := db.QueryRow(`SELECT r.id,r.intent_id,r.expires_at FROM instances i JOIN reservations r ON r.id=i.reservation_id WHERE i.id='i1' AND r.state='held'`).Scan(&id, &origin, &deadline); err != nil || id != "old" || origin != "original" || deadline != expiry {
				t.Fatalf("current=%s origin=%s deadline=%s err=%v", id, origin, deadline, err)
			}
			if used, err := meter.CeilingUsage(ctx, db, "owner", clock); err != nil || used != 60 {
				t.Fatalf("held minutes %d error %v", used, err)
			}
		})
	}
}

func TestCreditRefreshRequiresTheSubscriptionDeadline(t *testing.T) {
	db := renewalLedger(t, "running")
	credits := &renewingCredits{}
	svc := Service{DB: db, Meter: meter.Service{Credits: credits}, Window: time.Hour, Now: renewalTime}
	if _, err := db.Exec("UPDATE reservations SET expires_at=''"); err != nil {
		t.Fatal(err)
	}
	if err := svc.RenewReservations(t.Context()); err == nil || len(credits.order) > 0 {
		t.Fatalf("missing authority accepted: %v %v", credits.order, err)
	}
}
