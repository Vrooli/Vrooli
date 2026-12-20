package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
	browserextension "github.com/vrooli/vrooli/packages/browserextension-go"
)

const chromeExtensionPath = "/api/v1/browser/chrome-extension"

func chromeExtensionInstall() browserextension.InstallStatus {
	repoRoot := cliutil.ResolveRepoRoot()
	executable, _ := os.Executable()
	candidates := browserextension.DeviceControlInstallCandidates(repoRoot, executable)
	if envDir := strings.TrimSpace(os.Getenv("VROOLI_DEVICE_CONTROL_EXTENSION_DIR")); envDir != "" {
		candidates = append([]string{envDir}, candidates...)
	}
	return browserextension.BuildInstallStatus(candidates, os.Getenv("VROOLI_DEVICE_CONTROL_EXTENSION_STORE_URL"))
}

func chromeExtensionHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !p.Verified || p.Source != "local_workspace" {
		http.Error(w, "Local workspace required", http.StatusForbidden)
		return
	}
	status := chromeExtensionInstall()
	if !status.Available {
		http.Error(w, "Chrome extension unavailable", http.StatusNotFound)
		return
	}
	response := struct {
		browserextension.InstallStatus
		Path string `json:"path,omitempty"`
	}{InstallStatus: status, Path: status.Folder}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
