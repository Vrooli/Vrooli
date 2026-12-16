package surfaces

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/targetmodel"
)

func TestCatalogPartialInventoryRetainsOmittedSurfaceUntilRecovery(t *testing.T) {
	now := time.Now()
	first := offered("device-control", "desktop-1", now)
	second := offered("device-control", "desktop-2", now)
	currentFirst := offered("device-control", "desktop-1", now)
	currentFirst.DisplayLabel = "Office PC (fresh)"
	var calls atomic.Int32
	provider := providerFunc(func(context.Context) (ProviderResult, error) {
		switch calls.Add(1) {
		case 1:
			return ProviderResult{Surfaces: []targetmodel.SurfaceDescriptor{first, second}}, nil
		case 2:
			return ProviderResult{Surfaces: []targetmodel.SurfaceDescriptor{currentFirst}, Partial: true}, nil
		case 3:
			return ProviderResult{}, errors.New("owner unavailable")
		default:
			return ProviderResult{Surfaces: []targetmodel.SurfaceDescriptor{first, second}}, nil
		}
	})
	catalog, err := NewCatalog([]Source{{Owner: "device-control", Provider: provider}}, time.Second, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	catalog.List(context.Background())

	partial := catalog.List(context.Background())
	if partial.Sources[0].State != "partial" || partial.Sources[0].ReasonCode != "incomplete_inventory" {
		t.Fatalf("partial status was not explicit: %+v", partial.Sources[0])
	}
	if len(partial.Surfaces) != 2 {
		t.Fatalf("partial inventory dropped the omitted saved surface: %+v", partial.Surfaces)
	}
	current, err := partial.Resolve("", &currentFirst.Ref)
	if err != nil || len(current) != 1 || current[0].DisplayLabel != currentFirst.DisplayLabel || current[0].Capabilities[0].State != targetmodel.CapabilityReady {
		t.Fatalf("fresh current row was duplicated or replaced by stale data: %+v, %v", current, err)
	}
	retained, err := partial.Resolve("", &second.Ref)
	if err != nil || len(retained) != 1 || retained[0].Capabilities[0].State != targetmodel.CapabilityUnknown || retained[0].Capabilities[0].ReasonCode != "source_partial" {
		t.Fatalf("omitted exact surface was not retained as stale: %+v, %v", retained, err)
	}

	unavailable := catalog.List(context.Background())
	retained, err = unavailable.Resolve("", &second.Ref)
	if err != nil || len(retained) != 1 || unavailable.Sources[0].State != "unavailable" || retained[0].Capabilities[0].ReasonCode != "source_unavailable" {
		t.Fatalf("retained reference disappeared on subsequent loss: snapshot=%+v match=%+v err=%v", unavailable, retained, err)
	}

	recovered := catalog.List(context.Background())
	retained, err = recovered.Resolve("", &second.Ref)
	if err != nil || len(retained) != 1 || recovered.Sources[0].State != "ready" || retained[0].Capabilities[0].State != targetmodel.CapabilityReady {
		t.Fatalf("owner recovery did not restore the same reference: snapshot=%+v match=%+v err=%v", recovered, retained, err)
	}
}

func TestCatalogRetentionIsCredentialScopedAndCompleteRemovalWins(t *testing.T) {
	now := time.Now()
	result := ProviderResult{Surfaces: []targetmodel.SurfaceDescriptor{offered("device-control", "private", now)}}
	provider := providerFunc(func(context.Context) (ProviderResult, error) { return result, nil })
	catalog, err := NewCatalog([]Source{{Owner: "device-control", Provider: provider}}, time.Second, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithBearerToken(context.Background(), "alice")
	initial := catalog.List(ctx)
	initial.Surfaces[0].Capabilities[0].Capability = "mutated"
	result = ProviderResult{Partial: true}
	for _, token := range []string{"", "bob"} {
		if len(catalog.List(WithBearerToken(context.Background(), token)).Surfaces) != 0 {
			t.Fatal("retained inventory crossed credentials")
		}
	}
	rows := catalog.List(ctx).Surfaces
	if len(rows) != 1 || rows[0].Capabilities[0].Capability == "mutated" {
		t.Fatal("lost or aliased retained inventory")
	}
	result.Partial = false
	catalog.List(ctx)
	result.Partial = true
	if len(catalog.List(ctx).Surfaces) != 0 {
		t.Fatal("complete removal was ignored")
	}
}
