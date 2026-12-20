package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

func TestChromeExtensionPath(t *testing.T) {
	router := mux.NewRouter()
	router.Use(localWorkspaceAccess("4000", "proof", "owner"))
	router.HandleFunc(chromeExtensionPath, chromeExtensionHandler).Methods(http.MethodGet)
	for _, name := range []string{"local", "tunnel", "signed-in", "missing-proof"} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, chromeExtensionPath, nil)
			r.RemoteAddr = "127.0.0.1:1234"
			r.Header.Set(workspaceProof, "proof")
			r.Header.Set("X-Forwarded-Host", "localhost:4000")
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			switch name {
			case "tunnel":
				r.Header.Set("CF-Connecting-IP", "192.0.2.1")
			case "signed-in":
				r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{Subject: "owner", Verified: true, Kind: identity.ActorHuman, Source: "remote"}))
			case "missing-proof":
				r.Header.Del(workspaceProof)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("response cacheable")
			}
			if name != "local" {
				if w.Code != 403 {
					t.Fatal(w.Code)
				}
				return
			}
			want, err := filepath.Abs("../../device-control/extension")
			var got struct{ Path string }
			if err != nil || w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Path != want {
				t.Fatalf("expected %q, got %d %s", want, w.Code, w.Body.String())
			}
		})
	}
}

func TestChromeExtensionDescriptorIncludesInstallContract(t *testing.T) {
	repoRoot := cliutil.ResolveRepoRoot()
	dir := filepath.Join(repoRoot, "scenarios", "device-control", "extension")
	t.Setenv("VROOLI_DEVICE_CONTROL_EXTENSION_DIR", dir)
	t.Setenv("VROOLI_DEVICE_CONTROL_EXTENSION_STORE_URL", "https://chromewebstore.google.com/detail/vrooli/example")
	router := mux.NewRouter()
	router.Use(localWorkspaceAccess("4000", "proof", "owner"))
	router.HandleFunc(chromeExtensionPath, chromeExtensionHandler).Methods(http.MethodGet)
	r := httptest.NewRequest(http.MethodGet, chromeExtensionPath, nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set(workspaceProof, "proof")
	r.Header.Set("X-Forwarded-Host", "localhost:4000")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var response struct {
		Path         string   `json:"path"`
		ExtensionID  string   `json:"extension_id"`
		Version      string   `json:"version"`
		Channel      string   `json:"channel"`
		InstallMode  string   `json:"install_mode"`
		StoreURL     string   `json:"store_url"`
		Protocols    []string `json:"protocol_versions"`
		Capabilities []string `json:"capabilities"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.ExtensionID != "offokopcpedbcbhcpgfclbhgnibkjeem" || response.Version == "" || response.Channel != "stable" ||
		response.InstallMode != "store" || response.StoreURL != "https://chromewebstore.google.com/detail/vrooli/example" ||
		!slices.Contains(response.Protocols, "1") || !slices.Contains(response.Capabilities, "selected-tab-control") ||
		response.Path != dir {
		t.Fatalf("descriptor = %#v", response)
	}
}
