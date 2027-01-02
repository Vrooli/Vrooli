package releasebootstrap

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHandlerServesTheCanonicalReleaseAndInstallPaths(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "install.ps1"), []byte("Write-Output 'ok'"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler := Handler(dir)
	for _, requestPath := range []string{
		"/public/bridge/release/install.ps1",
		"/public/bridge/release/v1.2.3/install.ps1",
		"/public/bridge/release/v1.2.3/install/install.ps1",
	} {
		request := httptest.NewRequest(http.MethodGet, requestPath, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s status=%d", requestPath, response.Code)
		}
		if response.Body.String() != "Write-Output 'ok'" {
			t.Fatalf("%s body=%q", requestPath, response.Body.String())
		}
	}
}

func TestHandlerRefusesTraversalMissingLinksAndOtherMethods(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "asset.exe"), []byte("bin"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir), "secret"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "asset.exe"), filepath.Join(dir, "linked.exe")); err != nil {
		t.Fatal(err)
	}
	handler := Handler(dir)
	check := func(method, requestPath string, want int) {
		request := httptest.NewRequest(method, requestPath, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != want {
			t.Errorf("%s %s status=%d want=%d", method, requestPath, response.Code, want)
		}
	}
	check(http.MethodGet, "/public/bridge/release/v1.2.3/../secret", http.StatusNotFound)
	check(http.MethodGet, "/public/bridge/release/v1.2.3/..", http.StatusNotFound)
	check(http.MethodGet, "/public/bridge/release/v1.2.3/", http.StatusNotFound)
	check(http.MethodGet, "/public/bridge/release/v1.2.3/missing.exe", http.StatusNotFound)
	check(http.MethodGet, "/public/bridge/release/v1.2.3/linked.exe", http.StatusNotFound)
	check(http.MethodPost, "/public/bridge/release/v1.2.3/asset.exe", http.StatusMethodNotAllowed)
}

func TestMountRequiresAnAbsoluteExistingDirectory(t *testing.T) {
	mux := http.NewServeMux()
	if Mount(mux, "relative/release") {
		t.Fatal("mounted a relative directory")
	}
	if Mount(mux, "/nonexistent/vrooli-release") {
		t.Fatal("mounted a missing directory")
	}
	if !Mount(mux, t.TempDir()) {
		t.Fatal("did not mount an absolute existing directory")
	}
}

func TestReleaseBaseNamesTheStagedRelease(t *testing.T) {
	dir := t.TempDir()
	if _, ok := ResolveDir(); ok {
		t.Skip("environment already configures a media directory")
	}
	if base := ReleaseBase("http://192.168.1.173:18767"); base != "" {
		t.Fatalf("unconfigured release base = %q", base)
	}
	t.Setenv("VROOLI_MANAGED_RELEASE_FILES", dir)
	if _, ok := ResolveDir(); !ok {
		t.Fatal("did not resolve the configured media directory")
	}
	if base := ReleaseBase("http://192.168.1.173:18767"); base != "" {
		t.Fatalf("release base without a staged version = %q", base)
	}
	if err := os.WriteFile(filepath.Join(dir, "release-info.json"), []byte(`{"version":"v3.2.0-local"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "http://192.168.1.173:18767/public/bridge/release/v3.2.0-local"
	if got := ReleaseBase("http://192.168.1.173:18767/"); got != want {
		t.Fatalf("release base = %q, want %q", got, want)
	}
	if got := ReleaseVersion(dir); got != "v3.2.0-local" {
		t.Fatalf("release version = %q", got)
	}
}
