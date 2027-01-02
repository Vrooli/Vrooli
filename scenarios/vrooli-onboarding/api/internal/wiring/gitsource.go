package wiring

import (
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/gitsource"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// GitSource joins the app-facing Git source flow to the real deployment-manager
// source-build HTTP contract, the existing onboarding state, and the existing
// shared package planner. It never holds a server credential for the producer.
func GitSource(auth func() authn.Config, planner gitsource.Planner) *gitsource.Service {
	return gitsource.New(gitsource.Config{
		Client:  &gitsource.HTTPClient{Auth: auth, Resolve: discovery.ResolveScenarioURLDefault},
		Planner: planner,
		Packages: &gitsource.LocalPackageStore{
			StateDir:     installation.StateDir,
			PublisherKey: publisherKey(),
		},
		StateDir: installation.StateDir,
		Now:      installation.Now,
	})
}

// publisherKey uses the existing installation release trust root. It adds no
// new key or trust authority: source checkout uses the checked-in anchor and a
// bundled desktop uses its pinned catalog anchor, falling back to the embedded
// installer release key.
func publisherKey() []byte {
	if roots, err := installation.ResolveRoots(); err == nil && roots.CatalogRoot != "" {
		if raw, err := os.ReadFile(filepath.Join(roots.CatalogRoot, "install", "vrooli-release.pub")); err == nil && len(raw) > 0 {
			return raw
		}
	}
	return installtrust.ReleasePublicKey()
}
