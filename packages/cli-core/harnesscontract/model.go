package harnesscontract

import "strings"

// NormalizeModelID returns the canonical provider-qualified identity used by
// policy, evidence and telemetry. It is idempotent: an already-qualified id is
// returned unchanged.
//
// Keeping this in the contract package is deliberate. Policy resolves a role to
// one identity, evidence gates that identity, and telemetry prices it; if each
// layer normalized differently, the same model would appear as two models and a
// measured bill could not be joined to its evidence.
// IsLocalModel reports whether an identity names a local model and returns its
// bare id. A bare id is local; an `ollama/` prefix is local; any other provider
// namespace is hosted and is gated by its own provider contract.
func IsLocalModel(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false
	}
	if strings.HasPrefix(value, "ollama/") {
		return strings.TrimPrefix(value, "ollama/"), true
	}
	if strings.Contains(value, "/") {
		return "", false
	}
	return value, true
}

// LocalModelIdentity is the context-aware form used when the caller knows the
// exact local identities. Ollama names may contain slashes (for example
// `model-forge/granite-opencode:lora-v2` or `huihui_ai/granite:8b`), so a slash
// alone cannot mean "hosted". A known local id, a bare id, or an `ollama/`
// reference is local; any other provider namespace is hosted.
func LocalModelIdentity(value string, known map[string]bool) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false
	}
	if strings.HasPrefix(value, "ollama/") {
		bare := strings.TrimPrefix(value, "ollama/")
		return bare, true
	}
	if known[value] {
		return value, true
	}
	if !strings.Contains(value, "/") {
		return value, true
	}
	return "", false
}

func NormalizeModelID(id, provider string) (string, string) {
	id = strings.TrimSpace(id)
	provider = strings.TrimSpace(provider)
	if id == "" {
		return "", provider
	}
	if provider == "" {
		return id, ""
	}
	prefix := provider + "/"
	if strings.HasPrefix(id, prefix) {
		return id, provider
	}
	return prefix + id, provider
}
