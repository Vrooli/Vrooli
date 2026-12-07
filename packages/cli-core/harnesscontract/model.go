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
