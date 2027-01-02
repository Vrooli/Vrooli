package bootstrap

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"audio-tools/internal/ai/chains"
	"audio-tools/internal/ai/ttschain"
	"audio-tools/internal/capabilities"
	"audio-tools/internal/catalog"
	"audio-tools/internal/store"
	ttsmocks "audio-tools/testsupport/ai/ttschain/mocks"
	"github.com/vrooli/vrooli/packages/capacity"
)

type fixedProviderConfig struct{ config store.ProviderConfig }

func (f fixedProviderConfig) Get(context.Context) (store.ProviderConfig, error) { return f.config, nil }

func TestStartupAppliesSavedRoutingAndEnvironmentUpperBounds(t *testing.T) {
	coordinator := &chains.Coordinator{TTS: ttschain.NewChain(ttschain.Options{
		BYOK: ttschain.NewBYOKProvider(map[string]ttschain.BYOKAdapter{
			"openai-tts": &ttsmocks.FakeBYOK{IDStr: "openai-tts", Available: true},
		}),
		EnableBYOK: true,
	})}
	env := Env{EnableBYOK: true, EnableVrooli: true, EnableLocal: true}
	reader := fixedProviderConfig{config: store.ProviderConfig{BYOKEnabled: false, VrooliEnabled: true, LocalEnabled: true}}
	if err := applyStoredProviderRouting(context.Background(), reader, coordinator, env); err != nil {
		t.Fatalf("apply saved provider routing: %v", err)
	}
	if got := coordinator.Probe(context.Background()).TTS.BYOK; got {
		t.Fatal("saved BYOK disable was ignored at startup")
	}

	reader.config.BYOKEnabled = true
	env.EnableBYOK = false
	if err := applyStoredProviderRouting(context.Background(), reader, coordinator, env); err != nil {
		t.Fatalf("apply provider routing under environment cap: %v", err)
	}
	if got := coordinator.Probe(context.Background()).TTS.BYOK; got {
		t.Fatal("persisted preference bypassed the environment's BYOK upper bound")
	}

	env.EnableBYOK = true
	if err := applyStoredProviderRouting(context.Background(), reader, coordinator, env); err != nil {
		t.Fatalf("re-enable provider routing: %v", err)
	}
	if got := coordinator.Probe(context.Background()).TTS.BYOK; !got {
		t.Fatal("saved BYOK enable was not applied when the environment permits it")
	}
}

func TestBYOKCredentialCheckersAreGeneratedFromProviderCatalog(t *testing.T) {
	checkers, err := declaredBYOKCredentialCheckers(nil, nil)
	if err != nil {
		t.Fatalf("declaredBYOKCredentialCheckers: %v", err)
	}
	want := map[string]string{}
	for _, provider := range catalog.All() {
		if provider.Status != catalog.StatusActive || provider.Tier != catalog.TierBYOK || provider.Probe == nil {
			continue
		}
		if len(provider.Capabilities) != 1 {
			t.Fatalf("catalog provider %q has %d capabilities for one provider health row", provider.ID, len(provider.Capabilities))
		}
		want[provider.ID] = string(provider.Capabilities[0])
	}
	if len(checkers) != len(want) {
		t.Fatalf("generated %d BYOK checkers, want %d from active probed provider declarations", len(checkers), len(want))
	}
	for providerID, capability := range want {
		checker, ok := checkers[providerID].(*capabilities.BYOKCredentialChecker)
		if !ok {
			t.Fatalf("checker %q has type %T; want BYOKCredentialChecker", providerID, checkers[providerID])
		}
		if checker.ProviderID != providerID || checker.Capability != capability || checker.Probe == nil {
			t.Errorf("checker %q = %+v; want declared capability %q and a catalog-backed probe", providerID, checker, capability)
		}
	}
	if _, exists := checkers["openrouter"]; exists {
		t.Fatal("OpenRouter must not receive a direct HTTP health probe for a request-scoped BYOK key")
	}
}

func TestLocalTTSBootstrapIdentityComesFromCatalog(t *testing.T) {
	for _, resource := range []string{"kokoro", "kale-tts"} {
		provider := declaredTTSProviderForResource(resource)
		if provider.ResourceSlug != resource || provider.Tier != catalog.TierLocal {
			t.Fatalf("resource %q resolved to unexpected provider: %+v", resource, provider)
		}
		if _, ok := catalog.ByID(provider.ID); !ok {
			t.Fatalf("resolved provider %q is absent from provider catalog", provider.ID)
		}
		adapterID, voiceMap := declaredTTSAdapter(provider.ID)
		if adapterID == "" || len(voiceMap) == 0 {
			t.Fatalf("provider %q has no catalog-backed adapter mapping", provider.ID)
		}
		role := "default"
		if resource == "kale-tts" {
			role = "fast"
		}
		modelID := declaredTTSModelID(provider.ID, role)
		model, ok := catalog.DefaultModels().ByID(modelID)
		if !ok || model.Capability != catalog.CapabilityTTS || !model.HasRole(role) {
			t.Fatalf("provider %q bootstrap model %q does not satisfy role %q", provider.ID, modelID, role)
		}
	}

	kokoro := declaredTTSProviderForResource("kokoro")
	aliases := catalog.RuntimeAliasesForProvider(kokoro.ID)
	if len(aliases) == 0 || aliases[0] != "kokoro-local" {
		t.Fatalf("Kokoro chain runtime identity = %v; expected catalog-declared alias", aliases)
	}
	kale := declaredTTSProviderForResource("kale-tts")
	if kale.Status != catalog.StatusPlanned {
		t.Fatalf("Kale provider status changed unexpectedly: %q", kale.Status)
	}
}

func TestSherpaBatchRouteUsesItsOwnEndpointAndIdentity(t *testing.T) {
	broker := new(capacity.HostBroker)
	defer broker.Close()
	model := catalog.Model{
		ID: "offline-fixture", ProviderIDs: []string{"sherpa-stt"},
		BatchAdapterID: "sherpa-offline-pcm", RuntimeCompositionSHA256: "expected",
	}
	models := catalog.NewModelCatalog(catalog.Seed{Models: []catalog.Model{model}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz/offline-stt" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"composition_sha256":"expected"}`)
	}))
	defer server.Close()
	if got := declaredBatchModelsForAdapter(models, server.URL, "vllm-openai-chat-audio", broker); len(got) != 0 {
		t.Fatalf("vLLM endpoint received Sherpa model binding: %v", got)
	}
	routes := declaredBatchModelsForAdapter(models, server.URL, model.BatchAdapterID, broker)
	route := routes[model.ID]
	if route == nil || !route.IsAvailable(t.Context()) {
		t.Fatalf("Sherpa model route failed readiness: %v", routes)
	}
}
