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
	for _, winner := range []string{"release", "other worker", "expiry", "refresh"} {
		t.Run(winner, func(t *testing.T) {
			db := renewalLedger(t, "INSTANCE_STATE_RUNNING")
			clock := renewalTime()
			ledger := instance.Repository{DB: db}
			release := instance.Release{Key: "fixture-manual-release", Owner: "owner", InstanceID: "i1", Provider: "fake", ProviderInstanceID: "remote", Action: "release", CreatedAt: clock}
			credits := &renewingCredits{}
			svc := Service{DB: db, Meter: meter.Service{Credits: credits}, Window: time.Hour, Now: func() time.Time { return clock }}
			captured := renewalCandidate{instance: "i1", tenant: "owner", previous: "old", intent: "original", amount: 60}
			switch winner {
			case "release":
				if _, ok, err := ledger.BeginRelease(ctx, release, "old"); err != nil || !ok {
					t.Fatalf("release claim: %v", err)
				}
			case "other worker", "refresh":
				if err := svc.RenewReservations(ctx); err != nil {
					t.Fatal(err)
				}
				if _, _, err := ledger.BeginRelease(ctx, release, "old"); err == nil {
					t.Fatal("stale release reference accepted")
				}
			case "expiry":
				clock = clock.Add(24 * time.Hour)
			}
			// The worker selected the previous reservation before the competing write.
			if winner != "refresh" {
				if err := svc.renew(ctx, captured); err != nil {
					t.Fatal(err)
				}
			}
			if err := svc.RenewReservations(ctx); err != nil {
				t.Fatal(err)
			}
			want := "reserve:next-1,release:next-1"
			current := "old"
			if winner == "refresh" || winner == "other worker" {
				current = "next-1"
				want = "reserve:next-1,release:old"
				if winner == "other worker" {
					want += ",reserve:next-2,release:next-2"
				}
			}
			if got := strings.Join(credits.order, ","); got != want {
				t.Fatalf("credit order %s want %s", got, want)
			}
			var id, origin string
			if err := db.QueryRow(`SELECT r.id,r.intent_id FROM instances i JOIN reservations r ON r.id=i.reservation_id WHERE i.id='i1' AND r.state='held'`).Scan(&id, &origin); err != nil || id != current || origin != "original" {
				t.Fatalf("current=%s origin=%s err=%v", id, origin, err)
			}
			if used, err := meter.CeilingUsage(ctx, db, "owner", clock); err != nil || used != 60 {
				t.Fatalf("held minutes %d error %v", used, err)
			}
		})
	}
}
