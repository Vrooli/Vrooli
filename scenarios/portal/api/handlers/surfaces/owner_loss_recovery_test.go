package surfaces

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/targetmodel"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	surfacesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	surfacesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	"portal/internal/surfaces"
)

func TestConnectRetainsSelectedReferenceThroughItsOwnerLossAndRecovery(t *testing.T) {
	now := time.Now()
	available := true
	selected := targetmodel.SurfaceDescriptor{
		Ref: targetmodel.SurfaceRef{
			Target:        targetmodel.TargetRef{OwnerScenario: "device-control", ResourceID: "desktop-7"},
			OwnerScenario: "device-control", SurfaceID: "desktop-7",
		},
		Kind: targetmodel.SurfaceDesktop, DisplayLabel: "Studio workstation", DesktopSessionID: "login-7", DisplayIDs: []string{"monitor-1"},
		ProtocolVersions: []string{"vrooli.desktop.v1"},
		Capabilities: []targetmodel.CapabilityFact{{
			Capability: "desktop.session", State: targetmodel.CapabilityReady,
			EvidenceID: "probe", ObservedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Minute),
		}},
	}
	catalog, err := surfaces.NewCatalog([]surfaces.Source{{Owner: "device-control", Provider: catalogProviderFunc(func(context.Context) (surfaces.ProviderResult, error) {
		if !available {
			return surfaces.ProviderResult{}, errors.New("desktop owner unreachable")
		}
		return surfaces.ProviderResult{Surfaces: []targetmodel.SurfaceDescriptor{selected}}, nil
	})}}, time.Second, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	_, handler := surfacesconnect.NewSurfaceCatalogServiceHandler(&Handler{Catalog: catalog})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := surfacesconnect.NewSurfaceCatalogServiceClient(server.Client(), server.URL)

	initial, err := client.List(context.Background(), connect.NewRequest(&surfacesv1.ListRequest{}))
	if err != nil || len(initial.Msg.Surfaces) != 1 {
		t.Fatalf("initial owner inventory unavailable: response=%+v err=%v", initial, err)
	}
	saved := initial.Msg.Surfaces[0].GetRef()

	available = false
	lost, err := client.Resolve(context.Background(), connect.NewRequest(&surfacesv1.ResolveRequest{ExactRef: saved}))
	if err != nil {
		t.Fatal(err)
	}
	if len(lost.Msg.Matches) != 1 || lost.Msg.Matches[0].GetRef().GetSurfaceId() != "desktop-7" {
		t.Fatalf("selected exact reference disappeared during its owner's outage: %+v", lost.Msg)
	}
	if lost.Msg.Sources[0].GetState() != "unavailable" || lost.Msg.Matches[0].GetCapabilities()[0].GetState() != commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_UNKNOWN {
		t.Fatalf("owner loss was not explicit and fail-closed: %+v", lost.Msg)
	}

	available = true
	recovered, err := client.Resolve(context.Background(), connect.NewRequest(&surfacesv1.ResolveRequest{ExactRef: saved}))
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered.Msg.Matches) != 1 || recovered.Msg.Sources[0].GetState() != "ready" || recovered.Msg.Matches[0].GetCapabilities()[0].GetState() != commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_READY {
		t.Fatalf("same selected owner reference did not recover: %+v", recovered.Msg)
	}
}

type catalogProviderFunc func(context.Context) (surfaces.ProviderResult, error)

func (f catalogProviderFunc) List(ctx context.Context) (surfaces.ProviderResult, error) {
	return f(ctx)
}
