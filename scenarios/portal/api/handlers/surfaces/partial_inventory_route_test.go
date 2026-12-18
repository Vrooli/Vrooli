package surfaces

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/targetmodel"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	surfacesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	surfacesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	"net/http/httptest"
	portalsurfaces "portal/internal/surfaces"
)

type partialInventoryProvider struct {
	calls    atomic.Int32
	complete []targetmodel.SurfaceDescriptor
	partial  []targetmodel.SurfaceDescriptor
}

func (p *partialInventoryProvider) List(context.Context) (portalsurfaces.ProviderResult, error) {
	call := p.calls.Add(1)
	if call == 1 || call >= 4 {
		return portalsurfaces.ProviderResult{Surfaces: p.complete}, nil
	}
	return portalsurfaces.ProviderResult{Surfaces: p.partial, Partial: true}, nil
}

func TestSurfaceCatalogConnectRetainsSelectionAcrossPartialInventoryAndRecovery(t *testing.T) {
	now := time.Now()
	first := routeSurface("desktop-1", "Office PC", now)
	second := routeSurface("desktop-2", "Studio Mac", now)
	currentFirst := routeSurface("desktop-1", "Office PC (fresh)", now)
	provider := &partialInventoryProvider{
		complete: []targetmodel.SurfaceDescriptor{first, second},
		partial:  []targetmodel.SurfaceDescriptor{currentFirst},
	}
	catalog, err := portalsurfaces.NewCatalog([]portalsurfaces.Source{{Owner: "web-console", Provider: provider}}, time.Second, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(catalog).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := surfacesconnect.NewSurfaceCatalogServiceClient(server.Client(), server.URL)

	initial, err := client.List(context.Background(), connect.NewRequest(&surfacesv1.ListRequest{}))
	if err != nil || len(initial.Msg.Surfaces) != 2 {
		t.Fatalf("initial complete catalog: response=%+v err=%v", initial, err)
	}
	saved := initial.Msg.Surfaces[1].GetRef()

	partial, err := client.List(context.Background(), connect.NewRequest(&surfacesv1.ListRequest{}))
	if err != nil || len(partial.Msg.Surfaces) != 2 || partial.Msg.Sources[0].GetState() != "partial" || partial.Msg.Sources[0].GetReasonCode() != "incomplete_inventory" {
		t.Fatalf("partial inventory hid or misreported retained selection: response=%+v err=%v", partial, err)
	}
	var retained *commonv1.SurfaceDescriptor
	var freshCount int
	for _, surface := range partial.Msg.Surfaces {
		if surface.GetRef().GetSurfaceId() == saved.GetSurfaceId() {
			retained = surface
		}
		if surface.GetRef().GetSurfaceId() == "desktop-1" {
			freshCount++
			if surface.GetDisplayLabel() != "Office PC (fresh)" {
				t.Fatalf("stale descriptor shadowed current provider row: %+v", surface)
			}
		}
	}
	if freshCount != 1 || retained == nil || retained.GetCapabilities()[0].GetState() != commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_UNKNOWN || retained.GetCapabilities()[0].GetReasonCode() != "source_partial" {
		t.Fatalf("partial response did not retain the exact stale row: fresh=%d retained=%+v", freshCount, retained)
	}

	resolved, err := client.Resolve(context.Background(), connect.NewRequest(&surfacesv1.ResolveRequest{ExactRef: saved}))
	if err != nil || len(resolved.Msg.Matches) != 1 || resolved.Msg.Matches[0].GetRef().GetSurfaceId() != "desktop-2" || resolved.Msg.Sources[0].GetState() != "partial" {
		t.Fatalf("exact saved selection failed during partial inventory: response=%+v err=%v", resolved, err)
	}

	recovered, err := client.List(context.Background(), connect.NewRequest(&surfacesv1.ListRequest{}))
	if err != nil || len(recovered.Msg.Surfaces) != 2 || recovered.Msg.Sources[0].GetState() != "ready" {
		t.Fatalf("owner recovery did not restore the complete list: response=%+v err=%v", recovered, err)
	}
	for _, surface := range recovered.Msg.Surfaces {
		if surface.GetRef().GetSurfaceId() == "desktop-2" && surface.GetCapabilities()[0].GetState() != commonv1.SurfaceCapabilityState_SURFACE_CAPABILITY_STATE_READY {
			t.Fatalf("same selected item did not recover current capability facts: %+v", surface)
		}
	}
}

func routeSurface(id, label string, now time.Time) targetmodel.SurfaceDescriptor {
	return targetmodel.SurfaceDescriptor{
		Ref: targetmodel.SurfaceRef{
			Target:        targetmodel.TargetRef{OwnerScenario: "web-console", ResourceID: id},
			OwnerScenario: "web-console",
			SurfaceID:     id,
		},
		Kind:             targetmodel.SurfaceTerminal,
		DisplayLabel:     label,
		ProtocolVersions: []string{"vrooli.terminal.v1"},
		Capabilities: []targetmodel.CapabilityFact{{
			Capability: "terminal.session", State: targetmodel.CapabilityReady,
			EvidenceID: "owner-probe", ObservedAt: now, ExpiresAt: now.Add(time.Minute),
		}},
	}
}
