package surfaces

import (
	"context"
	"github.com/vrooli/api-core/discovery"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	d "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	"portal/internal/chatauth"
)

type deviceIdentity struct{}

func (deviceIdentity) Verify(_ context.Context, token string) (identity.Principal, error) {
	p := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "operator", ExpiresAt: time.Now().Add(time.Minute), Scopes: []string{"device-control:read"}}
	if token == "write" {
		p.Scopes = append(p.Scopes, "device-control:write")
	}
	if token == "service" {
		p.Kind = identity.ActorService
	}
	return p, nil
}

func TestConnectedDeviceApps(t *testing.T) {
	var lists, launches atomic.Int32
	owner := http.NewServeMux()
	owner.Handle(rpc.DeviceServiceListDevicesProcedure, connect.NewUnaryHandler(rpc.DeviceServiceListDevicesProcedure, func(_ context.Context, r *connect.Request[d.ListDevicesRequest]) (*connect.Response[d.ListDevicesResponse], error) {
		lists.Add(1)
		if r.Header().Get("Cookie") != "" || r.Header().Get("Authorization") == "" {
			t.Error("wrong forwarded proof")
		}
		return connect.NewResponse(&d.ListDevicesResponse{Devices: []*d.Device{
			{Id: "tv", Name: "TV", Status: "available", Health: "available", Serial: "private", Capabilities: []*d.CapabilitySnapshot{{Name: "app-lifecycle", Status: "available"}}},
			{Id: "speaker", Status: "available", Health: "available", Name: "speaker"},
		}}), nil
	}))
	owner.Handle(rpc.DeviceServiceLaunchAppProcedure, connect.NewUnaryHandler(rpc.DeviceServiceLaunchAppProcedure, func(_ context.Context, r *connect.Request[d.LaunchAppRequest]) (*connect.Response[d.LaunchAppResponse], error) {
		launches.Add(1)
		if r.Header().Get("Authorization") != "Bearer write" || r.Msg.Device != "id:tv" || r.Msg.Wake || r.Msg.Actor != "portal" || r.Msg.App != "YouTube" {
			t.Error("wrong dispatch")
		}
		return connect.NewResponse(&d.LaunchAppResponse{DeviceId: "tv", Status: "foreground_verified", Package: "com.player", ForegroundPackage: "com.player", Detail: "private"}), nil
	}))
	upstream := httptest.NewServer(owner)
	defer upstream.Close()
	router := mux.NewRouter()
	deviceAppModule(deviceApps{func(context.Context, string) (string, error) { return upstream.URL, nil }}, chatauth.New(deviceIdentity{}, nil)).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := rpc.NewDeviceServiceClient(server.Client(), server.URL)
	ctx := context.Background()
	for _, token := range []string{"", "service", "read", "write"} {
		r := connect.NewRequest(&d.LaunchAppRequest{Device: "id:tv", App: "YouTube"})
		if token != "" {
			r.Header().Set("Authorization", "Bearer "+token)
		}
		if token == "write" {
			r.Header().Set("X-Agent-Identity-Token", "run")
		}
		_, err := client.LaunchApp(ctx, r)
		require.Error(t, err)
	}
	require.Zero(t, lists.Load())
	read := connect.NewRequest(&d.ListDevicesRequest{})
	read.Header().Set("Authorization", "Bearer read")
	read.Header().Set("Cookie", "session=test")
	inventory, err := client.ListDevices(ctx, read)
	require.NoError(t, err)
	require.Len(t, inventory.Msg.Devices, 1)
	require.Empty(t, inventory.Msg.Devices[0].Serial)
	for _, device := range []string{"TV", "id:speaker", "id:tv"} {
		r := connect.NewRequest(&d.LaunchAppRequest{Device: device, App: "YouTube"})
		r.Header().Set("Authorization", "Bearer write")
		result, err := client.LaunchApp(ctx, r)
		if device != "id:tv" {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, "foreground_verified", result.Msg.Status)
		require.Empty(t, result.Msg.Detail)
	}
	require.EqualValues(t, 1, launches.Load())
}

// Opt-in read-only check of the actual inventory and local discovery route.
// The caller-facing account boundary is exercised independently above.
func TestLocalLaunchInventory(t *testing.T) {
	if os.Getenv("PORTAL_TEST_DEVICE_INVENTORY") != "1" {
		t.Skip("requires a running local device owner with launch targets")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	client, err := (deviceApps{discovery.ResolveScenarioURLDefault}).localOwner(ctx)
	require.NoError(t, err)
	targets, err := deviceTargets(ctx, http.Header{}, client, true, false)
	require.NoError(t, err)
	require.NotEmpty(t, targets)
	for _, v := range targets {
		require.NotEmpty(t, v.Id)
		require.NotEmpty(t, v.Name)
		require.Empty(t, v.Serial)
	}
	t.Logf("%d eligible launch targets", len(targets))
}
