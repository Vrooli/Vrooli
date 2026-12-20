package integration

import (
	"context"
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

func TestFleetReadAndReleaseUseBridgeLifecycle(t *testing.T) {
	mux := http.NewServeMux()
	active := &v1.Machine{Id: "current", Lifecycle: "active", Version: 3, Locators: []*v1.ConnectionLocator{{Kind: "hostname", Value: "mini"}}}
	archived := &v1.Machine{Id: "previous", Lifecycle: "archived", Version: 2, Locators: active.Locators}
	mux.Handle(rpc.MachineServiceListMachinesProcedure, connect.NewUnaryHandler(rpc.MachineServiceListMachinesProcedure, func(context.Context, *connect.Request[v1.ListMachinesRequest]) (*connect.Response[v1.ListMachinesResponse], error) {
		return connect.NewResponse(&v1.ListMachinesResponse{Machines: []*v1.Machine{archived, active}}), nil
	}))
	mux.Handle(rpc.MachineServiceGetMachineProcedure, connect.NewUnaryHandler(rpc.MachineServiceGetMachineProcedure, func(_ context.Context, r *connect.Request[v1.GetMachineRequest]) (*connect.Response[v1.GetMachineResponse], error) {
		m := active
		if r.Msg.Id == "previous" {
			m = archived
		}
		return connect.NewResponse(&v1.GetMachineResponse{Machine: m}), nil
	}))
	var calls atomic.Int32
	mux.Handle(rpc.MachineServiceArchiveMachineProcedure, connect.NewUnaryHandler(rpc.MachineServiceArchiveMachineProcedure, func(_ context.Context, r *connect.Request[v1.ArchiveMachineRequest]) (*connect.Response[v1.ArchiveMachineResponse], error) {
		if r.Msg.Id != "current" || r.Msg.Version != 3 {
			t.Error("wrong archive target or version")
		}
		if calls.Add(1) == 1 {
			return connect.NewResponse(&v1.ArchiveMachineResponse{Machine: archived}), nil
		}
		return connect.NewResponse(&v1.ArchiveMachineResponse{Machine: &v1.Machine{Id: "current", Lifecycle: "archived"}}), nil
	}))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := &BridgeClient{BaseURL: srv.URL, Client: srv.Client(), Token: func(context.Context) (string, error) { return "fixture-owner", nil }}
	ctx := context.Background()
	if id, ok, err := c.FindMachine(ctx, "mini"); err != nil || !ok || id != "current" {
		t.Fatalf("find: %v %v %v", id, ok, err)
	}
	if c.ArchiveMachine(ctx, "different") == nil {
		t.Fatal("wrong machine accepted")
	}
	if err := c.ArchiveMachine(ctx, "previous"); err != nil || calls.Load() != 0 {
		t.Fatalf("archived replay: %v", err)
	}
	if c.ArchiveMachine(ctx, "current") == nil {
		t.Fatal("response for another machine accepted")
	}
	if err := c.ArchiveMachine(ctx, "current"); err != nil {
		t.Fatal(err)
	}
}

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
			var creates, reads atomic.Int32
			mux.Handle(rpc.MachineServiceCreateMachineProcedure, connect.NewUnaryHandler(rpc.MachineServiceCreateMachineProcedure, func(_ context.Context, r *connect.Request[v1.CreateMachineRequest]) (*connect.Response[v1.CreateMachineResponse], error) {
				creates.Add(1)
				return connect.NewResponse(&v1.CreateMachineResponse{Machine: m}), nil
			}))
			mux.Handle(rpc.MachineServiceListMachinesProcedure, connect.NewUnaryHandler(rpc.MachineServiceListMachinesProcedure, func(context.Context, *connect.Request[v1.ListMachinesRequest]) (*connect.Response[v1.ListMachinesResponse], error) {
				reads.Add(1)
				return connect.NewResponse(&v1.ListMachinesResponse{Machines: []*v1.Machine{m}}), nil
			}))
			srv := httptest.NewServer(mux)
			defer srv.Close()
			client := &BridgeClient{BaseURL: srv.URL, Client: srv.Client(), Token: func(context.Context) (string, error) { return "fixture-owner", nil }}
			for _, readOnly := range []bool{false, true} {
				id, err := client.RegisterRental(context.Background(), host, since, readOnly)
				if (err == nil) != (tc.edit == nil) || (err == nil && id != eligible.Id) {
					t.Fatalf("id=%s err=%v", id, err)
				}
			}
			for _, address := range []string{"10.0.0.2", "127.0.0.1", "100.64.1.1", "169.254.169.254", "localhost", "::1", ""} {
				if _, err := client.RegisterRental(context.Background(), address, since, false); err == nil {
					t.Fatalf("accepted non-public rental %q", address)
				}
			}
			if creates.Load() != 1 || reads.Load() != 1 {
				t.Fatalf("unexpected effects %d/%d", creates.Load(), reads.Load())
			}
		})
	}
}
