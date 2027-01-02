package folders

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

// Exercise the local UI against the real HTTP adapter without adding test
// roots or test credentials to the running installation.
func TestFolderBrowser(t *testing.T) {
	if os.Getenv("PM_FOLDER_BROWSER") != "1" {
		t.Skip("requires local UI, Chrome and pnpm dependencies")
	}
	dir := filepath.Join(t.TempDir(), "My agents")
	for _, parent := range []string{"writing", "design"} {
		path := filepath.Join(dir, parent, "Reviewer")
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "AGENT.md"), []byte("private fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cli := filepath.Join(t.TempDir(), "prompt-manager")
	build := exec.Command("go", "build", "-o", cli, ".")
	build.Dir = "../../../cli"
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v: %s", err, output)
	}
	router := mux.NewRouter()
	router.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"status":"healthy"}`)) })
	Mount(router.PathPrefix("/api/v1").Subrouter(), t.TempDir(), dir)
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "test-human", Source: identity.SourcePersonalLocal, Verified: true, Scopes: []string{"prompt-manager:read", "prompt-manager:write"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		router.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
		switch r.URL.Path {
		case "/api/v1/agent-folders/link":
			if err := os.Rename(dir, dir+"-offline"); err != nil {
				t.Error(err)
			}
		case "/api/v1/agent-folders/unlink":
			if err := os.Rename(dir+"-offline", dir); err != nil {
				t.Error(err)
			}
		}
	}))
	defer server.Close()
	output := os.Getenv("PM_FOLDER_EVIDENCE_DIR")
	if output == "" {
		output = t.TempDir()
	}
	cmd := exec.Command("node", "scripts/world-smoke/sources.mjs", output)
	cmd.Dir = "../../../ui"
	cmd.Env = append(os.Environ(), "PM_FOLDER_FIXTURE="+server.URL, "PM_FOLDER_CLI="+cli)
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
	for _, parent := range []string{"writing", "design"} {
		body, err := os.ReadFile(filepath.Join(dir, parent, "Reviewer", "AGENT.md"))
		if err != nil || string(body) != "private fixture" {
			t.Fatal("source changed", err)
		}
	}
}
