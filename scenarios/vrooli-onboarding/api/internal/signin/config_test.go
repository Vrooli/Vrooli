package signin

import (
	"slices"
	"testing"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

func sources(config authn.Config) (names []identity.AuthSource) {
	for _, provider := range config.Providers {
		names = append(names, provider.Source())
	}
	return names
}

// Without a word in the settings of this app, the owner is known at their own
// address: Tunnel Manager says which one that is. The shared policy says what they
// may do there.
func TestTheOwnerIsKnownAwayFromThisComputer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VROOLI_AUTH_PROVIDERS", "")
	t.Setenv("VROOLI_AUTH_OWNER_BINDINGS", `[{"source":"cloudflare_access","subject":"a","canonical_subject":"b","scopes":["*"]}]`)
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	config := Config()
	if got, want := sources(config), []identity.AuthSource{identity.SourceOtherComputer, identity.SourcePersonalLocal, identity.SourceCloudflareAccess}; !slices.Equal(got, want) {
		t.Fatalf("who counts = %v, want %v", got, want)
	}
	if managed, ok := config.Providers[2].(*authn.ManagedCloudflareProvider); !ok || managed.Resource != "vrooli-onboarding" {
		t.Errorf("the address is asked for %#v", config.Providers[2])
	}
	if len(config.OwnerBindings) != 1 {
		t.Errorf("the shared policy is lost: %v", config.OwnerBindings)
	}
	t.Setenv("VROOLI_AUTH_MODE", "")
	if config = Config(); len(config.OwnerBindings) != 1 || !slices.Equal(sources(config), []identity.AuthSource{identity.SourceOtherComputer}) {
		t.Errorf("without that mode nobody counts by where they are: %v, policy %v", sources(config), config.OwnerBindings)
	}
}

// An old cookie of another sign-in never stands in the way of the person here.
func TestAnotherSignInDoesNotCountHere(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("VROOLI_AUTH_PROVIDERS", "scenario_authenticator")
	if got := sources(Config()); slices.Contains(got, identity.SourceScenarioAuthenticator) {
		t.Errorf("who counts = %v", got)
	}
}
