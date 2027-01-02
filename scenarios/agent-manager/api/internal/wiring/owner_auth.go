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

// agentHTTPAuthentication is the HTTP admission config. It adds two audiences to
// the native owner verifier:
//
//   - the swarm-manager create-run caller audience, and
//   - the installation's one owner sign-in, through the shared owner check
//     (authn.Config.WithOwnerSignIn). That sign-in carries role "owner" and
//     method "pwd" and is what every other owner-gated scenario accepts, so an
//     operator who proves identity at the local CLI is admitted here too instead
//     of dead-ending on a token minted for this one resource.
//
// The returned owner verifier keeps only the resource audience: broadening the
// *admission* surface must not broaden the credential verifier the orchestrator
// uses for run-owner operations.
func agentHTTPAuthentication(getenv func(string) string) (authn.Config, authn.TokenVerifier, error) {
	cfg, owner, err := agentAuthentication(getenv)
	if err != nil {
		return cfg, owner, err
	}
	// WithOwnerSignIn rebuilds the scenario-authenticator verifier and must run
	// before WithCreateRunCallerAudience, which wraps that verifier and would
	// otherwise hide it from the owner-sign-in seam. WithOwnerSignIn also applies
	// WithManagedCloudflare, so the tunnel verifier set up here replaces the
	// separate call the router used to make.
	cfg = cfg.WithOwnerSignIn("agent-manager")
	cfg = cfg.WithCreateRunCallerAudience("swarm-manager")
	return cfg, owner, nil
}
