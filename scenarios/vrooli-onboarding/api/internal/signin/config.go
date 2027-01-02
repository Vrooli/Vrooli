package signin

import (
	"os"
	"slices"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// Config says whose word counts here. Which of the owner's identities may do what
// is the shared policy of the installation, whatever the mode.
func Config() authn.Config {
	config, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		// An invalid optional provider declaration must not silently create an
		// unauthenticated mutation path. The shared middleware remains disabled;
		// mutation handlers fail closed without a principal.
		return authn.Config{}
	}
	// The person at this computer counts only where the installation says so. Without
	// that an API nobody configured has no one who may change anything.
	if strings.ToLower(strings.TrimSpace(os.Getenv("VROOLI_AUTH_MODE"))) != "personal_local" {
		config.Providers = append([]authn.Provider{callers()}, withCookies(config.Providers)...)
		return config
	}
	// Away from this computer the owner is known by their own address: Cloudflare
	// Access signs for them there. No other sign-in counts in this mode, so an old
	// cookie never stands in the way of the person here.
	access := slices.DeleteFunc(slices.Clone(config.Providers), func(provider authn.Provider) bool {
		return provider == nil || provider.Source() != identity.SourceCloudflareAccess
	})
	config.Providers = append([]authn.Provider{callers(), newPersonHere()}, access...)
	return config.WithManagedCloudflare(installation.ScenarioName)
}
