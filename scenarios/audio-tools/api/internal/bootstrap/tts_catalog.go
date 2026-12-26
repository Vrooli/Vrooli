package bootstrap

import (
	"fmt"
	"sort"

	"audio-tools/internal/capabilities"
	"audio-tools/internal/catalog"
)

func declaredAutoTTSProviders() []catalog.Provider {
	providers := make([]catalog.Provider, 0)
	for _, provider := range catalog.All() {
		if autoTTSProviderEligible(provider, catalog.DefaultModels()) {
			providers = append(providers, provider)
		}
	}
	sortAutoTTSProviders(providers)
	return providers
}

func sortAutoTTSProviders(providers []catalog.Provider) {
	sort.SliceStable(providers, func(i, j int) bool {
		return providers[i].TTSRuntime.AutoPriority < providers[j].TTSRuntime.AutoPriority
	})
}

// autoTTSProviderEligible keeps declaration priority subordinate to the
// provider/model registries. Automatic routing admits only active providers
// with an eligible default model; unmeasured candidates and experimental
// routes stay explicit opt-in choices.
func autoTTSProviderEligible(provider catalog.Provider, models *catalog.ModelCatalog) bool {
	runtime := provider.TTSRuntime
	if runtime == nil || runtime.AutoPriority <= 0 || models == nil || provider.Tier != catalog.TierLocal || provider.Kind != catalog.KindLocalResource {
		return false
	}
	for _, model := range models.ByProvider(provider.ID) {
		if model.Capability != catalog.CapabilityTTS || !model.HasRole(runtime.ModelRole) {
			continue
		}
		if model.Commercial != catalog.CommercialYes {
			continue
		}
		if provider.Status == catalog.StatusActive && runtime.ModelRole == "default" && model.DefaultEligible() {
			return true
		}
	}
	return false
}

func declaredTTSProviderForBackend(backendID string) (catalog.Provider, error) {
	for _, provider := range catalog.All() {
		if provider.Tier == catalog.TierLocal && provider.TTSRuntime != nil && (provider.TTSRuntime.BackendID == backendID || (provider.TTSRuntime.SharedRuntime != nil && provider.TTSRuntime.SharedRuntime.BackendID == backendID)) {
			return provider, nil
		}
	}
	return catalog.Provider{}, fmt.Errorf("audio-tools/bootstrap: no local TTS provider declares backend %q", backendID)
}

func declaredTTSBackendURL(provider catalog.Provider, backendID string, urls map[string]string) (string, error) {
	if provider.TTSRuntime == nil {
		return "", fmt.Errorf("audio-tools/bootstrap: provider %q has no TTS runtime declaration", provider.ID)
	}
	field := provider.TTSRuntime.URLField
	if shared := provider.TTSRuntime.SharedRuntime; shared != nil && shared.BackendID == backendID {
		field = shared.URLField
	}
	return declaredTTSURLField(provider.ID, field, urls)
}

// declaredTTSHealthURL keeps both readiness and request-liveness probes on the
// runtime endpoint declared beside the provider's URL and backend identity.
func declaredTTSHealthURL(provider catalog.Provider, backendID, baseURL string) (string, error) {
	if provider.TTSRuntime == nil {
		return "", fmt.Errorf("audio-tools/bootstrap: provider %q has no TTS runtime declaration", provider.ID)
	}
	runtime := provider.TTSRuntime
	if shared := runtime.SharedRuntime; shared != nil && shared.BackendID == backendID {
		return baseURL + shared.HealthPath, nil
	}
	if runtime.BackendID != backendID {
		return "", fmt.Errorf("audio-tools/bootstrap: provider %q does not declare TTS backend %q", provider.ID, backendID)
	}
	return baseURL + runtime.HealthPath, nil
}

func declaredTTSCacheBackend(provider catalog.Provider, backendID string) string {
	runtime := provider.TTSRuntime
	if runtime != nil && runtime.SharedRuntime != nil && runtime.SharedRuntime.BackendID == backendID {
		return runtime.SharedRuntime.CachePrefix + runtime.CacheBackend
	}
	if runtime == nil {
		return ""
	}
	return runtime.CacheBackend
}

func declaredTTSSpeedMode(provider catalog.Provider, backendID string) string {
	runtime := provider.TTSRuntime
	if runtime == nil {
		return ""
	}
	if shared := runtime.SharedRuntime; shared != nil && shared.BackendID == backendID && shared.SpeedMode != "" {
		return shared.SpeedMode
	}
	return runtime.SpeedMode
}

// declaredTTSURL uses a closed mapping from catalog URL fields to Env values.
// Catalog data cannot name arbitrary environment variables or trigger reflection.
func declaredTTSURL(provider catalog.Provider, urls map[string]string) (string, error) {
	if provider.TTSRuntime == nil {
		return "", fmt.Errorf("audio-tools/bootstrap: provider %q has no TTS runtime declaration", provider.ID)
	}
	return declaredTTSURLField(provider.ID, provider.TTSRuntime.URLField, urls)
}

func declaredTTSURLField(providerID, field string, urls map[string]string) (string, error) {
	switch field {
	case "KokoroURL":
		return urls["KokoroURL"], nil
	case "KaleURL":
		return urls["KaleURL"], nil
	case "SherpaURL":
		return urls["SherpaURL"], nil
	default:
		return "", fmt.Errorf("audio-tools/bootstrap: provider %q declares unsupported TTS URL field %q", providerID, field)
	}
}

func resolveTTSBackend(requested string, providers []catalog.Provider) (string, error) {
	if requested != "auto" {
		return requested, nil
	}
	if len(providers) == 0 {
		return "", fmt.Errorf("audio-tools/bootstrap: no qualified TTS providers declare auto_priority")
	}
	// Runtime selection is data-declared priority. Availability/startup belongs
	// to the first TTS request so bootstrap never starts or probes model services.
	return providers[0].TTSRuntime.BackendID, nil
}

func hasCapability(defs []capabilities.Def, id string) bool {
	for _, def := range defs {
		if def.ID == id {
			return true
		}
	}
	return false
}
