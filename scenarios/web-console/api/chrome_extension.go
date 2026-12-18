package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

const chromeExtensionPath = "/api/v1/browser/chrome-extension"

func chromeExtensionHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !p.Verified || p.Source != "local_workspace" {
		http.Error(w, "Local workspace required", http.StatusForbidden)
		return
	}
	dir := filepath.Join(cliutil.ResolveRepoRoot(), "scenarios", "scenario-to-extension", "templates", "selected-tab-bridge")
	manifest, err := os.Stat(filepath.Join(dir, "manifest.json"))
	if !filepath.IsAbs(dir) || err != nil || !manifest.Mode().IsRegular() {
		http.Error(w, "Chrome extension unavailable", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"path": dir})
}
