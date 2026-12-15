package handlers

import (
	"context"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	instance "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	registry "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestFleetTermsBoundToSessionAndEnrollment(t *testing.T) {
	due := timestamppb.Now()
	var calls atomic.Int32
	path := instanceconnect.InstanceServiceListFleetRentalsProcedure
	cm := httptest.NewServer(connect.NewUnaryHandler(path, func(ctx context.Context, req *connect.Request[instance.ListFleetRentalsRequest]) (*connect.Response[instance.ListFleetRentalsResponse], error) {
		calls.Add(1)
		if req.Header().Get("X-Vrooli-Local-Session") != "fixture" || req.Header().Get("Authorization") != "" || req.Header().Get("Cookie") != "" {
			t.Error("wrong caller proof forwarded")
		}
		return connect.NewResponse(&instance.ListFleetRentalsResponse{Rentals: []*instance.FleetRental{
			{NodeId: "mini", EnrollmentGeneration: 2, Provider: "hetzner", PriceObservedAt: timestamppb.Now(), MonthlyMinor: 599, Currency: "EUR", TaxBasis: "pre-tax", CleanupDueAt: timestamppb.Now()},
			{NodeId: "nyc", EnrollmentGeneration: 4, Provider: "digitalocean", Region: "nyc3", PriceObservedAt: timestamppb.Now(), MonthlyMinor: 599, Currency: "USD", TaxBasis: "pre-tax", CleanupDueAt: due},
		}}), nil
	}))
	defer cm.Close()
	reader := &fleetRentalReader{auth: authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("fixture")}}, resolve: func(context.Context, string) (string, error) { return cm.URL, nil }}
	node := &registry.Node{Id: "mini", RegistryRecordPresent: true, HeartbeatFresh: true, Dispatchable: true, EnrollmentGeneration: 2, OwnerRevision: 3, Scopes: []string{"system-monitor:read", "vrooli-bridge:read"}}
	nodes := []*registry.Node{node, {Id: "nyc", RegistryRecordPresent: true, HeartbeatFresh: true, Dispatchable: true, EnrollmentGeneration: 4, OwnerRevision: 3, Scopes: node.Scopes}}
	r := httptest.NewRequest("GET", "/machines?view=fleet", nil)
	r.RemoteAddr = "127.0.0.1:4343"
	r.Header.Set("Cookie", "other=private")
	r.Header.Set("Authorization", "Bearer unrelated")
	if reader.read(r, nodes) != nil || calls.Load() != 0 {
		t.Fatal("unverified session reached compute")
	}
	r.Header.Set("X-Vrooli-Local-Session", "fixture")
	r.Header.Set("X-Agent-Identity-Token", "fixture")
	if reader.read(r, nodes) != nil || calls.Load() != 0 {
		t.Fatal("agent inherited human session")
	}
	r.Header.Del("X-Agent-Identity-Token")
	terms := reader.read(r, nodes)
	if nyc := terms["nyc"]; nyc == nil || nyc.Provider != "digitalocean" || nyc.Region != "nyc3" || nyc.Currency != "USD" || nyc.CleanupDue == nil || !nyc.CleanupDue.Equal(due.AsTime()) {
		t.Fatal("missing DigitalOcean terms")
	}
	got := terms["mini"]
	if got == nil || got.MonthlyMinor != 599 || got.CleanupDue == nil {
		t.Fatal("missing approved terms")
	}
	node.EnrollmentGeneration++
	if reader.read(r, nodes)["mini"] != nil {
		t.Fatal("price from previous enrollment")
	}
	node.HeartbeatFresh = false
	nodes = nodes[:1]
	if reader.read(r, nodes) != nil || calls.Load() != 2 {
		t.Fatal("unreachable node caused a billing read")
	}
}
