package main

import (
	"encoding/json"
	"net/http"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/cli-core/cliutil"
	browserextension "github.com/vrooli/vrooli/packages/browserextension-go"
)

const browserExtensionsPath = "/api/v1/browser/extensions"

// browserExtensionsHandler returns the shared owner catalog. Device Control
// and Web Console call the same browserextension.OwnerCatalog builder so names,
// versions, permissions, icons and live interface URLs cannot drift between
// surfaces.
func browserExtensionsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	principal, err := authn.RequireIndependentHuman(r.Context())
	if err != nil || !validPaneHuman(principal) {
		http.Error(w, "Local workspace required", http.StatusForbidden)
		return
	}
	if _, err := authn.RequireCapability(r.Context(), "web-console:read"); err != nil {
		http.Error(w, "Local workspace required", http.StatusForbidden)
		return
	}
	items := browserextension.OwnerCatalog(
		r.Context(),
		cliutil.ResolveRepoRoot(),
		discovery.DefaultResolver().OwnerUIResolver(r),
	)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"extensions": items})
}
