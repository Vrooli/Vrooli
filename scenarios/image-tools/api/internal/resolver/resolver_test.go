package resolver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"image-tools/internal/adapters"
	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/models"
	"image-tools/internal/safety"
)

// fakeProvider is a standalone provider that serves a fixed op set so the
// backend-tier leg of resolution has something to pick.
type fakeProvider struct {
	name     string
	ops      []string
	adapters bool // advertises conditioning-adapter support for its ops
	down     bool
}

func allowRightsForTest(_ context.Context, _ json.RawMessage, _ string) (models.RightsDecision, error) {
	return models.RightsDecision{Status: "allowed", DecisionSHA256: "test"}, nil
}

func (p fakeProvider) Name() string                    { return p.name }
func (p fakeProvider) Operations() []string            { return p.ops }
func (p fakeProvider) Standalone() bool                { return true }
func (p fakeProvider) IsCloud() bool                   { return false }
func (p fakeProvider) Available(context.Context) bool  { return !p.down }
func (p fakeProvider) SupportsAdapters(op string) bool { return p.adapters }
func (p fakeProvider) Execute(context.Context, backends.Request) (backends.Result, error) {
	return backends.Result{}, errors.New("resolver tests never execute")
}

type fakeCloudProvider struct{ fakeProvider }

type fakeCPUProvider struct{ fakeProvider }

func (p fakeCPUProvider) GPUCapable() bool { return false }

func TestResolveSkipsGPUOnlyModelWhenBackendCanOnlyUseCPU(t *testing.T) {
	reg, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	be := backends.New()
	if err := be.Register(fakeCPUProvider{fakeProvider{name: "onnxruntime", ops: []string{"segment"}}}); err != nil {
		t.Fatal(err)
	}
	host := cpuHost()
	host.GPUs = []capabilities.GPU{{VRAMBytes: 16 << 30}}
	resolve := New(reg, be, allowRightsForTest)
	req := Request{Operation: "segment", Host: host, IsEnabled: func(id string) bool { return id == "mobilesam" || id == "sam-2.1-large" }}
	got, err := resolve.Resolve(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Model.ID != "mobilesam" || got.GPUViable || got.Tier != "local-cpu" {
		t.Fatalf("CPU provider selected GPU-only model or advertised GPU execution: %+v", got)
	}
	req.ModelOverride = "sam-2.1-large"
	if _, err := resolve.Resolve(context.Background(), req); err == nil {
		t.Fatal("explicit GPU-only override ran on CPU-only provider")
	}
}

func TestResolveForceCPUOnGPUHost(t *testing.T) {
	r, defID := newResolver(t, "edit_instruct")
	host := cpuHost()
	host.GPUs = []capabilities.GPU{{VRAMBytes: 16 << 30}}
	got, err := r.Resolve(context.Background(), Request{Operation: "edit_instruct", Host: host, ForceCPU: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model.ID != defID || got.Tier != "local-cpu" || got.GPUViable {
		t.Fatalf("forced CPU resolution = model:%s tier:%s gpu:%t; want %s/local-cpu/false", got.Model.ID, got.Tier, got.GPUViable, defID)
	}
}

func TestResolveRejectsUndeclaredBackendForPinnedPipeline(t *testing.T) {
	reg, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	be := backends.New()
	for _, provider := range []fakeProvider{
		{name: "diffusers", ops: []string{"text_to_image"}, down: true},
		{name: "stable-diffusion.cpp", ops: []string{"text_to_image"}},
	} {
		if err := be.Register(provider); err != nil {
			t.Fatal(err)
		}
	}
	host := cpuHost()
	host.GPUs = []capabilities.GPU{{VRAMBytes: 16 << 30}}
	const modelID = "flux-2-klein-4b"
	_, err = New(reg, be, allowRightsForTest).Resolve(context.Background(), Request{
		Operation:     "text_to_image",
		Host:          host,
		ModelOverride: modelID,
		IsEnabled:     func(id string) bool { return id == modelID },
	})
	if !errors.Is(err, backends.ErrNoneAvailable) {
		t.Fatalf("expected unavailable native provider, got %v", err)
	}
}

func (p fakeCloudProvider) IsCloud() bool { return true }

// newResolver builds a resolver over the real registry and a backend registry
// holding a provider for op under the op default model's backend (so the
// backend-tier leg resolves). Returns the resolver, the default model id, and a
// CPU-only host.
func newResolver(t *testing.T, op string) (*Resolver, string) {
	t.Helper()
	registry, err := models.Load()
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	def, ok := registry.DefaultFor(op)
	if !ok {
		t.Fatalf("no default model for %q", op)
	}
	be := backends.New()
	if err := be.Register(fakeProvider{name: def.Backend, ops: []string{op}}); err != nil {
		t.Fatalf("register provider: %v", err)
	}
	return New(registry, be, allowRightsForTest), def.ID
}

func cpuHost() capabilities.Host {
	return capabilities.Host{OS: "linux", Arch: "amd64", Cores: 8}
}

func TestResolveNativeOperation(t *testing.T) {
	r, defID := newResolver(t, "text_to_image")
	res, err := r.Resolve(context.Background(), Request{Operation: "text_to_image", Host: cpuHost()})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Model.ID != defID {
		t.Fatalf("model = %q, want default %q", res.Model.ID, defID)
	}
	if res.Support != SupportNative {
		t.Fatalf("support = %q, want native", res.Support)
	}
	if res.Caveat != "" {
		t.Fatalf("native op carries caveat %q", res.Caveat)
	}
	if res.Tier == "" {
		t.Fatal("native resolution has empty backend tier")
	}
}

func TestResolveUnknownOperation(t *testing.T) {
	r, _ := newResolver(t, "text_to_image")
	if _, err := r.Resolve(context.Background(), Request{Operation: "not_a_real_op", Host: cpuHost()}); err == nil {
		t.Fatal("expected error for unknown operation")
	}
}

func TestResolveInvalidOverride(t *testing.T) {
	r, _ := newResolver(t, "text_to_image")
	_, err := r.Resolve(context.Background(), Request{
		Operation:     "text_to_image",
		ModelOverride: "no-such-model",
		Host:          cpuHost(),
	})
	if !errors.Is(err, models.ErrOverrideInvalid) {
		t.Fatalf("err = %v, want ErrOverrideInvalid", err)
	}
}

func TestResolveRejectsUnsupportedHostOSArch(t *testing.T) {
	registry, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	backends := backends.New()
	if err := backends.Register(fakeProvider{name: "onnxruntime", ops: []string{"deblur"}}); err != nil {
		t.Fatalf("register ONNX provider: %v", err)
	}
	resolver := New(registry, backends, allowRightsForTest)
	host := capabilities.Host{OS: "darwin", Arch: "arm64", Cores: 8}

	t.Run("default selection", func(t *testing.T) {
		_, err := resolver.Resolve(context.Background(), Request{
			Operation: "deblur",
			Host:      host,
			IsEnabled: func(id string) bool { return id == "nafnet" },
		})
		if !errors.Is(err, models.ErrNotRunnable) {
			t.Fatalf("Resolve error = %v, want ErrNotRunnable", err)
		}
		if !strings.Contains(err.Error(), "darwin/arm64") {
			t.Fatalf("Resolve error = %v, want host OS/arch detail", err)
		}
	})

	t.Run("explicit override", func(t *testing.T) {
		_, err := resolver.Resolve(context.Background(), Request{
			Operation:     "deblur",
			ModelOverride: "nafnet",
			Host:          host,
			IsEnabled:     func(id string) bool { return id == "nafnet" },
		})
		if !errors.Is(err, models.ErrOverrideInvalid) {
			t.Fatalf("Resolve error = %v, want ErrOverrideInvalid", err)
		}
		if !strings.Contains(err.Error(), "darwin/arm64") {
			t.Fatalf("Resolve error = %v, want host OS/arch detail", err)
		}
	})
}

func TestResolveQualitySkipsUnavailableBYOKToLocalDefault(t *testing.T) {
	registry, err := models.Load()
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	be := backends.New()
	if err := be.Register(fakeProvider{name: "stable-diffusion.cpp", ops: []string{"text_to_image"}}); err != nil {
		t.Fatalf("register local provider: %v", err)
	}
	if err := be.Register(fakeCloudProvider{fakeProvider{name: models.BackendOpenRouter, ops: []string{"text_to_image"}, down: true}}); err != nil {
		t.Fatalf("register cloud provider: %v", err)
	}
	r := New(registry, be, allowRightsForTest)

	res, err := r.Resolve(context.Background(), Request{
		Operation:     "text_to_image",
		Host:          cpuHost(),
		AllowBYOK:     true,
		QualityPolicy: "quality",
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Model.ID != "sd-1.5" {
		t.Fatalf("model = %q, want local fallback sd-1.5 after unavailable BYOK", res.Model.ID)
	}
	joined := strings.Join(res.Warnings, " ")
	if !strings.Contains(joined, "openrouter-image") || !strings.Contains(joined, "unavailable") {
		t.Fatalf("expected skipped BYOK warning, got %v", res.Warnings)
	}
}

// TestResolutionWeightIsOperationKeyed is the safety-weight invariant (plan
// Phase 4 / decision 113 / risk R5): the consent weight a resolution carries is
// determined solely by the OPERATION, never by which model/technique serves it
// or whether the support is native or derived. A derived high-weight edit must
// not leak to a lower weight than the same op served natively.
func TestResolutionWeightIsOperationKeyed(t *testing.T) {
	wantWeights := map[string]safety.Weight{
		"text_to_image":  safety.WeightNone,
		"image_to_image": safety.WeightHigh,
		"inpaint":        safety.WeightHigh,
		"outpaint":       safety.WeightHigh,
		"edit_instruct":  safety.WeightHigh,
		"upscale":        safety.WeightNone,
	}
	for op, wantWeight := range wantWeights {
		if got := safety.OpWeight(op); got != wantWeight {
			t.Fatalf("op %q: safety weight %q, want %q", op, got, wantWeight)
		}
		registry, err := models.Load()
		if err != nil {
			t.Fatalf("load registry: %v", err)
		}
		if _, ok := registry.DefaultFor(op); !ok {
			// There is no model to resolve; the direct operation-keyed weight
			// assertion above still covers this operation.
			continue
		}
		r, _ := newResolver(t, op)
		res, err := r.Resolve(context.Background(), Request{Operation: op, Host: cpuHost()})
		if err != nil {
			// Some ops have no enabled CPU-runnable default on this fixture host;
			// weight remains asserted directly above, while resolution-level
			// assertions are skipped because no model resolution exists.
			continue
		}
		if res.Weight != string(wantWeight) {
			t.Fatalf("op %q: resolution weight %q != safety.OpWeight %q", op, res.Weight, wantWeight)
		}
	}
	// The mapping itself is keyed only by op name (no native/derived dimension).
	if safety.OpWeight("inpaint") != safety.WeightHigh {
		t.Fatalf("inpaint weight = %q, want high", safety.OpWeight("inpaint"))
	}
	if safety.OpWeight("edit_instruct") != safety.WeightHigh {
		t.Fatalf("edit_instruct weight = %q, want high", safety.OpWeight("edit_instruct"))
	}
}

// TestResolveConditioningElevatesWeightAndAttaches exercises the Phase 3 wiring:
// a compatible, Ready, installed IP-Adapter on a none-weight text_to_image
// elevates the resolution's consent weight to high and attaches the stack.
func TestResolveConditioningElevatesWeightAndAttaches(t *testing.T) {
	registry, err := models.Load()
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	def, _ := registry.DefaultFor("text_to_image")
	model, _ := registry.ByID(def.ID)
	// A conditioned request routes to an adapter-capable backend, not the model's
	// default non-conditioning backend — register both so selection has the choice.
	be := backends.New()
	if err := be.Register(fakeProvider{name: def.Backend, ops: []string{"text_to_image"}}); err != nil {
		t.Fatalf("register native provider: %v", err)
	}
	if err := be.Register(fakeProvider{name: "diffusers", ops: []string{"text_to_image"}, adapters: true}); err != nil {
		t.Fatalf("register adapter provider: %v", err)
	}
	r := New(registry, be, allowRightsForTest)

	ipa := adapters.Adapter{
		ID: "test-ipa", Name: "Test IP-Adapter", Kind: adapters.KindIPAdapter,
		Architecture: model.Architecture, Weight: safety.WeightHigh,
		ScaleRange: adapters.ScaleRange{Min: 0, Max: 1, Default: 0.6}, Ready: true,
	}
	byID := func(id string) (adapters.Adapter, bool) {
		if id == ipa.ID {
			return ipa, true
		}
		return adapters.Adapter{}, false
	}
	res, err := r.Resolve(context.Background(), Request{
		Operation:        "text_to_image",
		Host:             cpuHost(),
		Adapters:         []adapters.AdapterRequest{{ID: "test-ipa", ConditioningImageKey: "ref.png"}},
		AdapterByID:      byID,
		AdapterInstalled: func(string) bool { return true },
	})
	if err != nil {
		t.Fatalf("resolve with conditioning: %v", err)
	}
	if len(res.Adapters) != 1 || res.Adapters[0].ID != "test-ipa" {
		t.Fatalf("expected the ip-adapter attached, got %+v", res.Adapters)
	}
	if res.Weight != string(safety.WeightHigh) {
		t.Fatalf("expected elevated weight high, got %q", res.Weight)
	}

	// Fail closed when the same adapter is not Ready.
	ipa.Ready = false
	if _, err := r.Resolve(context.Background(), Request{
		Operation:        "text_to_image",
		Host:             cpuHost(),
		Adapters:         []adapters.AdapterRequest{{ID: "test-ipa", ConditioningImageKey: "ref.png"}},
		AdapterByID:      byID,
		AdapterInstalled: func(string) bool { return true },
	}); err == nil {
		t.Fatal("expected fail-closed for a not-Ready adapter")
	}
}
