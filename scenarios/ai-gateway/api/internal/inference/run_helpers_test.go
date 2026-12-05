package inference

import (
	"testing"

	"ai-gateway/internal/catalog"
	"ai-gateway/internal/providers"
)

func TestSourceAllowsCandidate(t *testing.T) {
	tests := []struct {
		name, source, provider string
		allowed                bool
		wantErr                bool
	}{
		{name: "unspecified accepts any provider", provider: providers.ProviderMetered, allowed: true},
		{name: "local accepts ollama", source: "local", provider: providers.ProviderOllama, allowed: true},
		{name: "local excludes hosted", source: "local", provider: providers.ProviderMetered},
		{name: "own key excludes metered", source: "own-key", provider: providers.ProviderMetered},
		{name: "credits accepts metered", source: "vrooli-credits", provider: providers.ProviderMetered, allowed: true},
		{name: "unknown source fails", source: "unknown", provider: providers.ProviderOllama, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := sourceAllowsCandidate(test.source, test.provider)
			if got != test.allowed {
				t.Fatalf("allowed = %v, want %v", got, test.allowed)
			}
			if (err != nil) != test.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestProviderAccountRefSelectsExactResourceCredential(t *testing.T) {
	adapter := providers.Adapter{HTTP: &providers.HTTPProvider{Declaration: catalog.Provider{CredentialIdentity: "vrooli/openrouter"}}}
	if !matchesProviderAccount("provider-account:vrooli/openrouter", adapter) {
		t.Fatal("exact resource credential identity was not admitted")
	}
	for _, ref := range []string{"provider-account:vrooli/orcarouter", "provider-account:vrooli/openrouter/other", "provider-account:unknown"} {
		if matchesProviderAccount(ref, adapter) {
			t.Fatalf("mismatched provider account %q was admitted", ref)
		}
	}
	if matchesProviderAccount("provider-account:vrooli/openrouter", providers.Adapter{Provider: providers.ProviderMetered}) {
		t.Fatal("provider account reference selected a non-resource provider")
	}
	resourceAdapter := providers.Adapter{Provider: providers.ProviderOpenRouter, CommandName: "resource-openrouter"}
	if !matchesProviderAccount("provider-account:vrooli/openrouter", resourceAdapter) {
		t.Fatal("generated resource credential identity was not admitted for the resource CLI adapter")
	}
}
