package main

import (
	"testing"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

// Prompt Manager must verify the control plane's scenario-authenticator token
// and managed Cloudflare identity just like Web Console. Without these
// providers a bearer-authenticated control-plane request fails as unavailable
// and private views stay closed.
func TestManagedAuthenticationAddsVerifiedCallerProviders(t *testing.T) {
	cfg, err := authn.FromEnvironment(func(string) string { return "" })
	if err != nil {
		t.Fatalf("FromEnvironment: %v", err)
	}
	if cfg.Enabled() {
		t.Fatal("expected empty environment to start without providers")
	}
	cfg = managedAuthentication(cfg)
	if !cfg.Enabled() {
		t.Fatal("managed authentication did not add providers")
	}
	var scenarioAuthenticator, managedCloudflare bool
	for _, provider := range cfg.Providers {
		switch provider.Source() {
		case identity.SourceScenarioAuthenticator:
			scenarioAuthenticator = true
		case identity.SourceCloudflareAccess:
			managedCloudflare = true
		}
	}
	if !scenarioAuthenticator {
		t.Fatal("scenario-authenticator provider missing")
	}
	if !managedCloudflare {
		t.Fatal("managed Cloudflare provider missing")
	}
}
