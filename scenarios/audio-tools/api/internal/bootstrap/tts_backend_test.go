package bootstrap

import (
	"context"
	"testing"

	"audio-tools/internal/catalog"
)

func TestResolveTTSBackendAutoUsesEligiblePriorityAndPreservesExplicitChoice(t *testing.T) {
	for _, tc := range []struct {
		name, requested string
		want            string
	}{
		{name: "auto uses the qualified Kokoro default", requested: "auto", want: "kokoro"},
		{name: "explicit Kokoro", requested: "kokoro", want: "kokoro"},
		{name: "explicit Kale evaluation", requested: "kale-onnx", want: "kale-onnx"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveTTSBackend(tc.requested, declaredAutoTTSProviders())
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("resolved backend = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDeclaredQualifiedDefaultTTSProviderUsesProviderAndModelDeclarations(t *testing.T) {
	providers := catalog.All()
	models := catalog.DefaultModels()
	got := declaredQualifiedDefaultTTSProvider(providers, models)
	if got.TTSRuntime == nil || got.TTSRuntime.ModelRole != "default" {
		t.Fatalf("selected provider %q does not declare the default TTS role", got.ID)
	}
	found := false
	for _, model := range models.ByProvider(got.ID) {
		if model.Capability == catalog.CapabilityTTS && model.HasRole(got.TTSRuntime.ModelRole) && model.DefaultEligible() {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("selected provider %q has no eligible declared default model", got.ID)
	}
	if got.ResourceSlug == "" {
		t.Fatalf("selected provider %q has no resource for bootstrap", got.ID)
	}
}

func TestResolveTTSBackendAutoFailsWhenNoProviderIsEligible(t *testing.T) {
	if _, err := resolveTTSBackend("auto", nil); err == nil {
		t.Fatal("auto TTS should fail closed when no qualified provider is declared")
	}
}

func TestAutoTTSEligibilityAdmitsOnlyQualifiedActiveDefaultRoutes(t *testing.T) {
	models := catalog.DefaultModels()
	kokoro, ok := catalog.ByID("kokoro-tts")
	if !ok || !autoTTSProviderEligible(kokoro, models) {
		t.Fatal("active Kokoro with an available, commercially usable default model should be auto-eligible")
	}
	kale, ok := catalog.ByID("kale-tts")
	if !ok {
		t.Fatal("Kale declaration is missing")
	}
	if kale.TTSRuntime == nil || kale.TTSRuntime.ModelRole != "fast" || kale.Status != catalog.StatusPlanned {
		t.Fatalf("Kale must remain an explicit planned fast route, got status=%q runtime=%+v", kale.Status, kale.TTSRuntime)
	}
	if autoTTSProviderEligible(kale, models) {
		t.Fatal("planned experimental Kale must not be auto-eligible")
	}
	providers := declaredAutoTTSProviders()
	if len(providers) != 1 || providers[0].ID != "kokoro-tts" {
		t.Fatalf("auto providers = %v, want only kokoro-tts", providerIDs(providers))
	}

	// Explicit opt-in status/model checks still guard a hypothetical active
	// provider: a candidate fast model cannot become the automatic default.
	runtimeCopy := *kale.TTSRuntime
	kale.TTSRuntime = &runtimeCopy
	kale.Status = catalog.StatusActive
	if autoTTSProviderEligible(kale, models) {
		t.Fatal("active Kale fast role must still not be auto-eligible as a default")
	}
	kale.Status = catalog.StatusPlanned
}

func TestSortAutoTTSProvidersUsesDeclaredPriority(t *testing.T) {
	first := catalog.Provider{ID: "first", TTSRuntime: &catalog.TTSRuntime{AutoPriority: 20}}
	second := catalog.Provider{ID: "second", TTSRuntime: &catalog.TTSRuntime{AutoPriority: 10}}
	ordered := []catalog.Provider{first, second}
	sortAutoTTSProviders(ordered)
	if ordered[0].ID != "second" || ordered[1].ID != "first" {
		t.Fatalf("priority order = %q, %q; want second, first", ordered[0].ID, ordered[1].ID)
	}
}

func providerIDs(providers []catalog.Provider) []string {
	ids := make([]string, len(providers))
	for i, provider := range providers {
		ids[i] = provider.ID
	}
	return ids
}

func TestDeclaredTTSProviderResolvesRuntimeIdentityFromBackendDeclaration(t *testing.T) {
	for _, provider := range declaredAutoTTSProviders() {
		got, err := declaredTTSProviderForBackend(provider.TTSRuntime.BackendID)
		if err != nil {
			t.Fatalf("backend %q: %v", provider.TTSRuntime.BackendID, err)
		}
		if got.ID != provider.ID || got.TTSRuntime.ModelRole != provider.TTSRuntime.ModelRole {
			t.Errorf("backend %q resolved to provider %q, want %q", provider.TTSRuntime.BackendID, got.ID, provider.ID)
		}
		modelID := declaredTTSModelID(provider.ID, provider.TTSRuntime.ModelRole)
		if modelID == "" {
			t.Errorf("backend %q has no declared model identity", provider.TTSRuntime.BackendID)
		}
		adapterID, voices := declaredTTSAdapter(provider.ID)
		if adapterID != provider.AdapterID || len(voices) == 0 {
			t.Errorf("backend %q identity adapter=%q declared=%q voices=%v", provider.TTSRuntime.BackendID, adapterID, provider.AdapterID, voices)
		}
		if provider.TTSRuntime.CacheBackend == "" {
			t.Errorf("backend %q has no declared cache namespace", provider.TTSRuntime.BackendID)
		}
		if got := declaredTTSSpeedMode(provider, provider.TTSRuntime.BackendID); got != provider.TTSRuntime.SpeedMode {
			t.Errorf("backend %q speed mode = %q, want declared %q", provider.TTSRuntime.BackendID, got, provider.TTSRuntime.SpeedMode)
		}
	}
	if _, err := declaredTTSProviderForBackend("undeclared-backend"); err == nil {
		t.Fatal("unknown backend should fail closed")
	}
}

func TestDeclaredSherpaRuntimeKeepsKokoroIdentityAndNamespacedCache(t *testing.T) {
	provider, err := declaredTTSProviderForBackend("sherpa-onnx")
	if err != nil {
		t.Fatal(err)
	}
	if provider.ID != "kokoro-tts" || provider.TTSRuntime.SharedRuntime == nil {
		t.Fatalf("Sherpa runtime provider = %#v, want Kokoro with a declared shared runtime", provider)
	}
	runtime := provider.TTSRuntime.SharedRuntime
	if runtime.URLField != "SherpaURL" || runtime.HealthPath != "/healthz/tts" {
		t.Fatalf("shared runtime endpoint = %#v", runtime)
	}
	if got := declaredTTSCacheBackend(provider, "sherpa-onnx"); got != "sherpa-onnx:kokoro" {
		t.Fatalf("Sherpa cache namespace = %q", got)
	}
	if got := declaredTTSModelIDForBackend(provider, "sherpa-onnx"); got != "kokoro-82m-v1.0-sherpa-int8" {
		t.Fatalf("Sherpa provider model identity = %q", got)
	}
	if got := declaredTTSRuntimeModelIDForBackend(provider, "sherpa-onnx"); got != "kokoro" {
		t.Fatalf("Sherpa protocol model = %q", got)
	}
	if got := declaredTTSSpeedMode(provider, "sherpa-onnx"); got != "native" {
		t.Fatalf("Sherpa speed mode = %q, want shared-runtime declaration", got)
	}
	url, err := declaredTTSBackendURL(provider, "sherpa-onnx", map[string]string{"SherpaURL": "http://sherpa.test"})
	if err != nil || url != "http://sherpa.test" {
		t.Fatalf("Sherpa URL = %q, err=%v", url, err)
	}
}

func TestDeclaredTTSHealthURLUsesProviderRuntimeHealthPath(t *testing.T) {
	provider, err := declaredTTSProviderForBackend("kale-onnx")
	if err != nil {
		t.Fatal(err)
	}
	got, err := declaredTTSHealthURL(provider, "kale-onnx", "http://kale.test")
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://kale.test/healthz" {
		t.Fatalf("Kale health URL = %q, want the declared runtime endpoint", got)
	}
	if _, err := declaredTTSHealthURL(provider, "wrong-backend", "http://kale.test"); err == nil {
		t.Fatal("health URL resolution should fail for a backend not owned by the provider")
	}
}

func TestDeclaredTTSURLRejectsUnknownEndpointField(t *testing.T) {
	provider := catalog.Provider{ID: "bad-tts", TTSRuntime: &catalog.TTSRuntime{URLField: "ARBITRARY_ENV"}}
	if _, err := declaredTTSURL(provider, map[string]string{"ARBITRARY_ENV": "http://example.test"}); err == nil {
		t.Fatal("expected unsupported endpoint field to fail closed")
	}
}

func TestLoadDefaultsTTSBackendToAuto(t *testing.T) {
	t.Setenv("AUDIO_TTS_BACKEND", "")
	if got := Load().TTSBackend; got != "auto" {
		t.Fatalf("default TTS backend = %q, want auto", got)
	}
}

func TestResolveTTSStartupPlanPreservesConfiguredLPBSBaseURL(t *testing.T) {
	const configured = "https://lpbs.example.test"
	_, env, err := resolveTTSStartupPlan(context.Background(), Env{
		TTSBackend:  "kokoro",
		LPBSBaseURL: configured,
	})
	if err != nil {
		t.Fatal(err)
	}
	if env.LPBSBaseURL != configured {
		t.Fatalf("LPBS base URL = %q, want configured override %q", env.LPBSBaseURL, configured)
	}
}
