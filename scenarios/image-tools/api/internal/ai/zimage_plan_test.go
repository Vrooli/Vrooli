package ai

import (
	"errors"
	"testing"

	"github.com/vrooli/api-core/blobstore"

	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/models"
	"image-tools/internal/storage"
)

func TestZImageCandidatePlansOnlyWithExplicitInstalledGPURoute(t *testing.T) {
	seed, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	candidate, ok := seed.ByID("z-image-turbo-q3k")
	if !ok || candidate.Enabled || !candidate.CapabilityLabels.ExplicitUseOnly {
		t.Fatal("expected a disabled explicit-use candidate")
	}
	candidate.ID += "-qualification"
	candidate.Enabled = true
	candidate.Disabled = nil
	candidate.Hardware.MinVRAMGB = 4
	registry, err := seed.WithCustom([]models.Model{candidate})
	if err != nil {
		t.Fatal(err)
	}
	providers := backends.New()
	native := &fakeProvider{name: candidate.Backend, ops: []string{"text_to_image"}}
	incumbent := &fakeProvider{name: "diffusers", ops: []string{"text_to_image"}}
	for _, provider := range []*fakeProvider{native, incumbent} {
		if err := providers.Register(provider); err != nil {
			t.Fatal(err)
		}
	}
	installed := false
	engine, err := NewEngine(Deps{
		Registry: registry, Backends: providers, Capacity: &fakeBroker{},
		Probe:           capabilities.FakeProbe{Host: capabilities.Host{OS: "linux", Arch: "amd64", GPUs: []capabilities.GPU{{VRAMBytes: 16 << 30}}}},
		Store:           storage.NewWithBlobStore(blobstore.NewMemoryBlobStore(), t.TempDir()),
		RightsEvaluator: allowRightsForTest,
		ModelInstalled:  func(id string) bool { return id != candidate.ID || installed },
	})
	if err != nil {
		t.Fatal(err)
	}
	autoAcquire := false
	req := PlanRequest{Operation: "text_to_image", RequireGPU: true, FallbackPolicy: "local_only", AutoAcquire: &autoAcquire}
	automatic, err := engine.Plan(t.Context(), req)
	if err != nil || automatic.ModelID != "flux-2-klein-4b" {
		t.Fatalf("automatic route = %+v, %v", automatic, err)
	}
	req.ModelOverride = candidate.ID
	if _, err := engine.Plan(t.Context(), req); !errors.Is(err, ErrModelNotInstalled) {
		t.Fatalf("missing candidate = %v", err)
	}
	installed = true
	explicit, err := engine.Plan(t.Context(), req)
	if err != nil || explicit.ModelID != candidate.ID || explicit.Provider != native.Name() || explicit.Tier != backends.TierLocalGPU.String() {
		t.Fatalf("explicit route = %+v, %v", explicit, err)
	}
}
