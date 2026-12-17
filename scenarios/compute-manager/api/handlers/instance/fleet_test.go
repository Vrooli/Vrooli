package instance

import (
	"connectrpc.com/connect"
	"context"
	"github.com/vrooli/api-core/identity"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	machines "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	"testing"
)

func currentMachine(id string) *machines.Machine {
	return &machines.Machine{Id: id, Lifecycle: "active", EnrollmentGeneration: 4, NodeLineage: []*machines.NodeLineage{
		{NodeId: "original", EnrollmentGeneration: 3},
		{NodeId: "mini", Current: true, EnrollmentGeneration: 4},
	}}
}

func (b *firstTouchBridgeFake) FleetMachines(context.Context) ([]*machines.Machine, error) {
	return []*machines.Machine{currentMachine("bridge-machine-1")}, nil
}

func TestRentalLinkRequiresUnambiguousCurrentLineage(t *testing.T) {
	for _, scenario := range []string{"archived", "removed", "superseded", "multiple links", "multiple machines", "legacy"} {
		m := currentMachine("machine")
		records := []*machines.Machine{m}
		switch scenario {
		case "archived", "removed":
			m.Lifecycle = scenario
		case "superseded":
			m.EnrollmentGeneration++
		case "multiple links":
			m.NodeLineage[0].Current = true
		case "multiple machines":
			records = append(records, currentMachine("other"))
		case "legacy":
			m.EnrollmentGeneration = 0
			m.NodeLineage[1].EnrollmentGeneration = 0
		}
		if got := currentLinks(records); len(got) != 0 {
			t.Errorf("%s: %+v", scenario, got)
		}
	}
}

func assertFleetRental(t *testing.T, s *service, owner context.Context) {
	t.Helper()
	req := connect.NewRequest(&v1.ListFleetRentalsRequest{})
	for _, p := range []identity.Principal{{}, {Kind: identity.ActorHuman, Source: identity.SourcePersonalLocal, Subject: "operator-1"}, {Kind: identity.ActorService, Subject: "operator-1", Verified: true}} {
		if _, err := s.ListFleetRentals(identity.WithPrincipal(context.Background(), p), req); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Errorf("unverified or non-human: %v", err)
		}
	}
	other := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Source: identity.SourcePersonalLocal, Subject: "other", Verified: true})
	if got, err := s.ListFleetRentals(other, req); err != nil || len(got.Msg.Rentals) != 0 {
		t.Fatalf("other owner %v %v", got, err)
	}
	got, err := s.ListFleetRentals(owner, req)
	if err != nil || len(got.Msg.Rentals) != 1 {
		t.Fatalf("owner rental %v %v", got, err)
	}
	r := got.Msg.Rentals[0]
	if r.NodeId != "mini" || r.EnrollmentGeneration != 4 || r.MonthlyMinor != 599 || r.Currency != "USD" || r.TaxBasis != "pre-tax" || r.CleanupDueAt != nil || r.PriceObservedAt == nil || r.Region != "" || r.Provider != "adopted-vps" {
		t.Fatalf("terms %v", r)
	}
}

func (b *managedBridgeFake) FleetMachines(context.Context) ([]*machines.Machine, error) {
	return []*machines.Machine{currentMachine("machine-1")}, nil
}

func TestFleetRentalUsesRunningDeadlineAndApprovedOwnerIntent(t *testing.T) {
	for _, name := range []string{"hetzner", "digitalocean"} {
		t.Run(name, func(t *testing.T) {
			s, _, db, _ := cloudFixture(t, false, name)
			ctx := directOwnerContext("operator")
			selection := cloudSelection()
			selection.IdempotencyKey = "fleet-1"
			selection.Provider = name
			if name == "digitalocean" {
				selection.Region = "nyc3"
				selection.Size = "s-1vcpu-1gb"
			}
			selection.LifetimeSeconds = 3541
			reviewFixture(s, selection)
			reviewed(t, s, ctx, selection)
			created, err := s.RequestInstance(ctx, connect.NewRequest(selection))
			if err != nil {
				t.Fatal(err)
			}
			read := func() []*v1.FleetRental {
				t.Helper()
				res, err := s.ListFleetRentals(ctx, connect.NewRequest(&v1.ListFleetRentalsRequest{}))
				if err != nil {
					t.Fatal(err)
				}
				return res.Msg.Rentals
			}
			got := read()
			if len(got) != 1 || got[0].Provider != name || got[0].Region != selection.Region || got[0].MonthlyMinor <= 0 || !got[0].CleanupDueAt.AsTime().Equal(created.Msg.Instance.ExpiresAt.AsTime()) {
				t.Fatalf("unexpected rental terms %+v for %v", got, created.Msg.Instance)
			}
			for _, query := range []string{
				"UPDATE instance_intents SET requested_by='other'",
				"UPDATE instances SET expires_at='bad'",
				"UPDATE instances SET size='different-size'",
				"UPDATE instances SET region='different-region'",
				"UPDATE spend_quotes SET region='different-region'",
				"UPDATE spend_quotes SET offer_id='different-offer'",
				"UPDATE spend_quotes SET quote_json=json_set(quote_json,'$.id','another-quote')",
				"UPDATE instances SET state='INSTANCE_STATE_DESTROYED'",
				"UPDATE spend_quotes SET monthly_minor=0",
				"UPDATE spend_admissions SET decision='refused'",
				"UPDATE instances SET spend_idempotency_key='missing'",
			} {
				if _, err := db.Exec("SAVEPOINT change; " + query); err != nil {
					t.Fatal(err)
				}
				if len(read()) != 0 {
					t.Errorf("projected rental after %s", query)
				}
				if _, err := db.Exec("ROLLBACK TO change; RELEASE change"); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
