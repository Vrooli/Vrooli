package commands

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/policy"
	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/residency"
	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/upstream"
)

func TestPlacementDoesNotEvictAnActivelyLeasedModel(t *testing.T) {
	registry := &residency.LeaseRegistry{Path: filepath.Join(t.TempDir(), "leases.json"), Now: time.Now}
	registry.LoadSlot = func(context.Context) (func(), error) { return func() {}, nil }
	registry.Hooks = residency.LeaseHooks{
		Identity:       func(context.Context, string) (string, error) { return "sha256:digest", nil },
		Admit:          func(context.Context, int64) (bool, string, error) { return true, "", nil },
		EnsureResident: func(context.Context, string, int64) error { return nil },
	}
	_, err := registry.Acquire(t.Context(), residency.LeaseRequest{Owner: "device-control", Role: "decide.local.accurate", Model: "winnow:e4b", Digest: "sha256:digest", MaxDwell: time.Minute, QueueTimeout: time.Second, DeclaredVRAMBytes: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	var unloads []string
	h := &Handlers{
		Leases: registry,
		Residents: func(context.Context) ([]upstream.ResidentModel, error) {
			return []upstream.ResidentModel{{Name: "winnow:e4b", Device: "cuda:0", SizeVRAM: 1 << 30}}, nil
		},
		DaemonDevice:  func(context.Context) (string, error) { return "cuda:0", nil },
		CapacityAdmit: func(context.Context, string, int64) (bool, string, error) { return false, "insufficient vram", nil },
		Unload:        func(_ context.Context, model string) error { unloads = append(unloads, model); return nil },
	}
	err = h.admitAccelerator(t.Context(), "kev:4b", &policy.ModelPlacement{Device: policy.PlacementDeviceGPU, VRAMBytes: 8 << 30}, nil, []upstream.ResidentModel{{Name: "winnow:e4b", Device: "cuda:0", SizeVRAM: 1 << 30}}, nil, true)
	if err == nil {
		t.Fatal("expected refusal when only resident is leased")
	}
	if len(unloads) != 0 {
		t.Fatalf("unloaded leased model(s): %v", unloads)
	}
}
