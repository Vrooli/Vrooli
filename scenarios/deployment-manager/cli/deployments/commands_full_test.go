package deployments

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDeployDesktopCoversPayloadSigningAndPresentation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/deploy-desktop" {
			_, _ = io.WriteString(w, `{"status":"success","profile_id":"demo","scenario":"example","duration":"2s","manifest_path":"manifest.json","steps":[{"name":"build","status":"success","message":"ok"},{"name":"package","status":"failed","error":"warning"}],"build_results":{"results":[{"platform":"linux","success":true,"output_path":"app"},{"platform":"win","success":false,"output_path":"app.exe","error":"failed"}]},"desktop_path":"desktop.AppImage","installers":{"linux":"installer.AppImage"},"next_steps":["review evidence"]}`)
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/profiles/") {
			_, _ = io.WriteString(w, `{"scenario":"example"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	cmd := New(testAPIClient(server.URL))
	config := filepath.Join(t.TempDir(), "signing.json")
	if err := os.WriteFile(config, []byte(`{"platform":"linux","key":"test"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cmd.DeployDesktop([]string{"demo", "--commit", "abc123", "--platforms", "linux, win", "--output", "/tmp/bundle", "--skip-build", "--skip-validation", "--skip-packaging", "--skip-installers", "--mode", "external-server", "--dry-run", "--signing-config", config, "--format", "json", "--timeout", "2m"}); err != nil {
		t.Fatalf("deploy desktop: %v", err)
	}
	if got := buildDeployPayload("demo", "", "linux, win", true, false, true, false, "bundled", false, durationPtr(30)); got["platforms"].([]any)[1] != "win" {
		t.Fatalf("platforms were not normalized: %#v", got["platforms"])
	}
	if err := cmd.DeployDesktop(nil); err == nil {
		t.Fatal("expected missing profile error")
	}
}

func TestDeployDesktopRejectsSigningConfigAndPrintsFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"scenario":"does-not-exist"}`)
			return
		}
		http.Error(w, "failed", http.StatusInternalServerError)
	}))
	defer server.Close()
	cmd := New(testAPIClient(server.URL))
	if err := cmd.DeployDesktop([]string{"demo", "--commit", "abc123", "--signing-config", filepath.Join(t.TempDir(), "missing.json")}); err == nil {
		t.Fatal("expected missing signing config error")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cmd.DeployDesktop([]string{"demo", "--commit", "abc123", "--signing-config", bad}); err == nil {
		t.Fatal("expected malformed signing config error")
	}
}

func durationPtr(value time.Duration) *time.Duration { return &value }

func TestDesktopDistributionSelection(t *testing.T) {
	for _, channel := range []string{"direct", "apple-store", "google-play", "microsoft-store"} {
		t.Run(channel, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]any
				if r.URL.Path != "/api/v1/deploy-desktop" || json.NewDecoder(r.Body).Decode(&payload) != nil || payload["git_commit_hash"] != "abc123" || payload["distribution"] != channel || (payload["bundle_tunnel_manager"] == true) != (channel == "direct") {
					t.Errorf("unexpected request %s %v", r.URL.Path, payload)
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"status":"success"}`)
			}))
			defer server.Close()
			cmd := New(testAPIClient(server.URL))
			args := []string{"demo", "--commit", "abc123", "--distribution", channel, "--format", "json"}
			if channel == "direct" {
				args = append(args, "--bundle-tunnel-manager")
			}
			if err := cmd.DeployDesktop(args); err != nil {
				t.Fatal(err)
			}
			if channel != "direct" && cmd.DeployDesktop(append(args, "--bundle-tunnel-manager")) == nil {
				t.Fatal("accepted tunnel in store build")
			}
		})
	}
}
