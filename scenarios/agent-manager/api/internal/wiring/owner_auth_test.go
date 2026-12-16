package wiring

import (
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"testing"
)

func TestOwnerUsesHTTPNativeVerifier(t *testing.T) {
	for _, providers := range []string{"", "scenario_authenticator"} {
		cfg, owner, err := agentAuthentication(func(k string) string {
			switch k {
			case "VROOLI_AUTH_PROVIDERS":
				return providers
			case "VROOLI_AUTH_SCENARIO_AUDIENCE":
				return "scenario-authenticator:agent-manager"
			}
			return ""
		})
		if err != nil || len(cfg.Providers) != 1 || owner == nil {
			t.Fatal(err)
		}
		verifier, ok := cfg.Providers[0].(*authn.JWTVerifier)
		if !ok || owner != verifier || verifier.Source() != identity.SourceScenarioAuthenticator {
			t.Fatal("owner credential would be verified independently of the native HTTP provider")
		}
	}
}
