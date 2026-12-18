package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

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
	c := &BridgeClient{BaseURL: srv.URL, Client: srv.Client()}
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
