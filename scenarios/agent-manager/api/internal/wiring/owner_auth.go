package wiring

import (
	"fmt"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

// agentAuthentication builds the same native audience, issuer and key source
// for HTTP authentication and verification of the offered owner credential.
// The additional forwarded create-run audience belongs only to HTTP admission.
func agentAuthentication(getenv func(string) string) (authn.Config, authn.TokenVerifier, error) {
	cfg, err := authn.FromEnvironment(getenv)
	if err != nil {
		return cfg, nil, err
	}
	cfg = cfg.WithScenarioAuthenticator("agent-manager")
	for _, provider := range cfg.Providers {
		if provider.Source() == identity.SourceScenarioAuthenticator {
			if verifier, ok := provider.(authn.TokenVerifier); ok {
				return cfg, verifier, nil
			}
		}
	}
	return cfg, nil, fmt.Errorf("agent-manager native owner verifier unavailable")
}
