package surfaces

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/targetmodel"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	surfacesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	surfacesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	attachedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/attached_devices"
	attachedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/attached_devices/attached_devices_v1connect"
	"portal/internal/surfaces"
)

type attachedDevicesFixture struct {
	attachedconnect.UnimplementedAttachedDeviceServiceHandler
	phase int
}

func (f *attachedDevicesFixture) ListAttachedDevices(_ context.Context, req *connect.Request[attachedv1.ListAttachedDevicesRequest]) (*connect.Response[attachedv1.ListAttachedDevicesResponse], error) {
	if req.Header().Get("Authorization") != "Bearer synthetic-owner-token" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nil)
	}
	phoneReachability := "reachable"
	if f.phase == 1 {
		phoneReachability = "unreachable"
	}
	return connect.NewResponse(&attachedv1.ListAttachedDevicesResponse{Devices: []*attachedv1.AttachedDevice{
		{Id: "phone-1", Name: "Field phone", HostNodeId: "host-phone", Kind: "android", Transports: []string{"adb", "remote-control"}, TrustState: "trusted", Reachability: phoneReachability},
		{Id: "tv-1", Name: "Meeting room display", HostNodeId: "host-tv", Kind: "android-tv", Transports: []string{"adb"}, TrustState: "trusted", Reachability: "reachable"},
	}}), nil
}

func TestAttachedDeviceTransportLossRetainsOtherDevicesAndExactReference(t *testing.T) {
	now := time.Date(2026, 11, 21, 22, 30, 0, 0, time.UTC)
	fixture := &attachedDevicesFixture{}
	path, ownerHandler := attachedconnect.NewAttachedDeviceServiceHandler(fixture)
	_ = path
	owner := httptest.NewServer(ownerHandler)
	defer owner.Close()
	provider := surfaces.BridgeAttachedProvider{
		ResolveURL: func(_ context.Context, scenario string) (string, error) {
			if scenario != "vrooli-bridge" {
				t.Fatalf("unexpected source owner %q", scenario)
			}
			return owner.URL, nil
		},
		Client: owner.Client(), Now: func() time.Time { return now },
	}
	catalog, err := surfaces.NewCatalog([]surfaces.Source{{Owner: "vrooli-bridge", Provider: provider}}, time.Second, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	_, portalHandler := surfacesconnect.NewSurfaceCatalogServiceHandler(&Handler{Catalog: catalog})
	portal := httptest.NewServer(portalHandler)
	defer portal.Close()
	client := surfacesconnect.NewSurfaceCatalogServiceClient(portal.Client(), portal.URL)
	list := func() *surfacesv1.ListResponse {
		req := connect.NewRequest(&surfacesv1.ListRequest{})
		req.Header().Set("Authorization", "Bearer synthetic-owner-token")
		response, err := client.List(context.Background(), req)
		if err != nil {
			t.Fatalf("list surfaces: %v", err)
		}
		return response.Msg
	}
	byID := func(response *surfacesv1.ListResponse, id string) *targetmodel.SurfaceRef {
		t.Helper()
		for _, surface := range response.Surfaces {
			if surface.GetRef().GetSurfaceId() == id {
				ref, err := targetmodel.SurfaceRefFromProto(surface.GetRef())
				if err != nil {
					t.Fatalf("decode %s reference: %v", id, err)
				}
				return &ref
			}
		}
		t.Fatalf("surface %s missing from %+v", id, response.Surfaces)
		return nil
	}

	initial := list()
	if len(initial.Surfaces) != 2 || initial.Sources[0].GetState() != "ready" {
		t.Fatalf("initial heterogeneous device list: %+v", initial)
	}
	phoneRef := byID(initial, "phone-1")

	fixture.phase = 1 // The phone remains known, but its transports are unreachable.
	lost := list()
	if len(lost.Surfaces) != 2 || lost.Sources[0].GetState() != "ready" {
		t.Fatalf("one device loss removed the inventory: %+v", lost)
	}
	if got := byID(lost, "phone-1"); *got != *phoneRef {
		t.Fatalf("phone identity changed during transport loss: before=%+v after=%+v", phoneRef, got)
	}
	phone, display := lost.Surfaces[0], lost.Surfaces[1]
	for _, surface := range lost.Surfaces {
		switch surface.GetRef().GetSurfaceId() {
		case "phone-1":
			phone = surface
		case "tv-1":
			display = surface
		}
	}
	if stateOf(phone, "device.transport.adb") != commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_UNKNOWN || stateOf(phone, "device.transport.remote-control") != commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_UNKNOWN || stateOf(display, "device.transport.adb") != commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_READY {
		t.Fatalf("transport loss was projected onto the wrong device: phone=%+v display=%+v", phone, display)
	}
	resolveReq := connect.NewRequest(&surfacesv1.ResolveRequest{ExactRef: phoneRef.Proto()})
	resolveReq.Header().Set("Authorization", "Bearer synthetic-owner-token")
	resolved, err := client.Resolve(context.Background(), resolveReq)
	if err != nil || len(resolved.Msg.Matches) != 1 || resolved.Msg.Matches[0].GetRef().GetSurfaceId() != "phone-1" {
		t.Fatalf("saved phone reference did not resolve during loss: response=%+v err=%v", resolved, err)
	}

	fixture.phase = 2
	recovered := list()
	if got := byID(recovered, "phone-1"); *got != *phoneRef || stateOf(findSurface(t, recovered, "phone-1"), "device.transport.adb") != commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_READY || stateOf(findSurface(t, recovered, "phone-1"), "device.transport.remote-control") != commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_READY {
		t.Fatalf("phone did not recover on the same reference: %+v", recovered)
	}
	if len(recovered.Surfaces) != 2 || stateOf(findSurface(t, recovered, "tv-1"), "device.transport.adb") != commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_READY {
		t.Fatalf("unaffected device changed during recovery: %+v", recovered)
	}
}

func findSurface(t *testing.T, response *surfacesv1.ListResponse, id string) *commonv1.SurfaceDescriptor {
	t.Helper()
	for _, surface := range response.Surfaces {
		if surface.GetRef().GetSurfaceId() == id {
			return surface
		}
	}
	t.Fatalf("surface %s missing", id)
	return nil
}

func stateOf(surface *commonv1.SurfaceDescriptor, capability string) commonv1.SurfaceCapabilityState {
	for _, fact := range surface.GetCapabilities() {
		if fact.GetCapability() == capability {
			return fact.GetState()
		}
	}
	return commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_UNSPECIFIED
}
