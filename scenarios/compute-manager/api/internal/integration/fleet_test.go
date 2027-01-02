package integration

import (
	"compute-manager/internal/rental"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines/machines_v1connect"
)

func TestRegisterRentalRequiresFreshUnclaimedMachine(t *testing.T) {
	since := time.Unix(1000, 0).UTC()
	const host = "192.0.2.90"
	eligible := &v1.Machine{Id: "current", Lifecycle: "active", CreatedAt: timestamppb.New(since), Locators: []*v1.ConnectionLocator{{Kind: "ip", Value: host}}}
	for _, tc := range []struct {
		name string
		edit func(*v1.Machine)
	}{
		{"fresh", nil},
		{"recycled IP", func(m *v1.Machine) { m.CreatedAt = timestamppb.New(since.Add(-time.Second)) }},
		{"creation date missing", func(m *v1.Machine) { m.CreatedAt = nil }},
		{"wrong locator", func(m *v1.Machine) { m.Locators[0].Value = "192.0.2.91" }},
		{"already enrolled", func(m *v1.Machine) { m.EnrollmentGeneration = 1 }},
		{"lineage", func(m *v1.Machine) { m.NodeLineage = []*v1.NodeLineage{{NodeId: "previous"}} }},
		{"another locator", func(m *v1.Machine) {
			m.Locators = append(m.Locators, &v1.ConnectionLocator{Kind: "hostname", Value: "vps.example"})
		}},
		{"released", func(m *v1.Machine) { m.Lifecycle = "archived" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := proto.CloneOf(eligible)
			if tc.edit != nil {
				tc.edit(m)
			}
			mux := http.NewServeMux()
			var creates atomic.Int32
			var asked atomic.Value
			mux.Handle(rpc.MachineServiceCreateMachineProcedure, connect.NewUnaryHandler(rpc.MachineServiceCreateMachineProcedure, func(_ context.Context, r *connect.Request[v1.CreateMachineRequest]) (*connect.Response[v1.CreateMachineResponse], error) {
				creates.Add(1)
				asked.Store(r.Msg.GetLocators()[0].GetValue())
				return connect.NewResponse(&v1.CreateMachineResponse{Machine: m}), nil
			}))
			srv := httptest.NewServer(mux)
			defer srv.Close()
			client := &BridgeClient{Address: func(context.Context) (string, error) { return srv.URL, nil }, Client: srv.Client(), Authorization: func(context.Context) (string, error) { return "Bearer fixture-owner", nil }}
			id, err := client.RegisterRental(context.Background(), host, 0, since)
			if (err == nil) != (tc.edit == nil) || (err == nil && id != eligible.Id) {
				t.Fatalf("id=%s err=%v", id, err)
			}
			// Bridge is told the port where it is not the usual one.
			for port, want := range map[int]string{22: host, 40022: host + ":40022"} {
				_, _ = client.RegisterRental(context.Background(), host, port, since)
				if asked.Load() != want {
					t.Fatalf("port %d: asked Bridge about %v", port, asked.Load())
				}
			}
			for _, address := range []string{"10.0.0.2", "127.0.0.1", "100.64.1.1", "169.254.169.254", "localhost", "::1", ""} {
				if _, err := client.RegisterRental(context.Background(), address, 0, since); err == nil {
					t.Fatalf("accepted non-public rental %q", address)
				}
			}
			if creates.Load() != 3 {
				t.Fatalf("asked Bridge %d times", creates.Load())
			}
		})
	}
}

func TestRentalRegistrationErrors(t *testing.T) {
	for code, want := range map[connect.Code]error{
		connect.CodePermissionDenied: rental.ErrRegistrationOwner,
		connect.CodeUnauthenticated:  rental.ErrRegistrationOwner,
		connect.CodeUnavailable:      rental.ErrRegistrationUnavailable,
		connect.CodeInvalidArgument:  rental.ErrRegistrationRejected,
	} {
		mux := http.NewServeMux()
		mux.Handle(rpc.MachineServiceCreateMachineProcedure, connect.NewUnaryHandler(rpc.MachineServiceCreateMachineProcedure, func(context.Context, *connect.Request[v1.CreateMachineRequest]) (*connect.Response[v1.CreateMachineResponse], error) {
			return nil, connect.NewError(code, errors.New("private details"))
		}))
		srv := httptest.NewServer(mux)
		c := &BridgeClient{Address: func(context.Context) (string, error) { return srv.URL, nil }, Authorization: func(context.Context) (string, error) { return "Bearer fixture", nil }}
		id, err := c.RegisterRental(t.Context(), "192.0.2.90", 22, time.Now())
		srv.Close()
		if id != "" || err != want {
			t.Fatalf("%v: id %q error %v", code, id, err)
		}
	}
}
