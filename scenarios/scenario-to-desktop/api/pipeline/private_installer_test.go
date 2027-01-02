package pipeline

import (
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"scenario-to-desktop-api/bundle"
	"scenario-to-desktop-api/generation"
)

type stagedBundle struct{}

func (stagedBundle) Package(_, manifest, output string, _ []string, root ...string) (*bundle.PackageResult, error) {
	return &bundle.PackageResult{
		ManifestPath: manifest,
		BundleDir:    filepath.Join(root[0], "platforms", output, "bundle"),
	}, nil
}

func TestPrivateInstallerUsesSameDirectoryAsBundle(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	t.Setenv("VROOLI_STORAGE_NAMESPACE", "")
	t.Setenv("VROOLI_SCENARIO", "")
	const id = "02c9f343-4fb2-4a30-95d1-499414df4547"
	const target = "linux-amd64"
	source := t.TempDir()
	manifest := filepath.Join(source, "bundle.json")
	if err := os.WriteFile(manifest, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, strategy := range []string{generation.DefaultStrategyID, generation.OptimizedStrategyID} {
		cfg := &PipelineConfig{
			ScenarioName: "notes", StrategyID: strategy, BundleManifestPath: manifest,
			LocationMode: "staging", ArtifactTrustMode: "development-local", Platforms: []string{target},
		}
		input := &StageInput{Config: cfg, PipelineID: id, ScenarioPath: source}
		result := NewBundleStage(WithBundlePackager(stagedBundle{})).Execute(t.Context(), input)
		if !result.IsSuccess() {
			t.Fatal(result.Error)
		}
		dir := filepath.Join(filepath.Dir(input.BundleResult.BundleDir), "dist-electron")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "Notes.AppImage")
		if err := os.WriteFile(path, []byte("test installer"), 0600); err != nil {
			t.Fatal(err)
		}
		if got, _ := privateInstallerDigest(id, cfg, map[string]string{target: path}); got == "" {
			t.Fatalf("no digest for %s under the actual bundle root", strategy)
		}
	}
}

func TestPrivateInstallerBindsExactStagedFile(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	t.Setenv("VROOLI_STORAGE_NAMESPACE", "")
	t.Setenv("VROOLI_SCENARIO", "")
	id := "02c9f343-4fb2-4a30-95d1-499414df4547"
	target := "linux-amd64"
	cfg := &PipelineConfig{ScenarioName: "notes", LocationMode: "staging", ArtifactTrustMode: "development-local", Platforms: []string{target}}
	_, desktop := resolvePipelineOutputPaths(cfg, "/scenarios/notes", id, "")
	path := filepath.Join(desktop, "dist-electron", "Notes-1.2.3.AppImage")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := []byte("original bytes")
	if err := os.WriteFile(path, body, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{target: path}
	digest, _ := privateInstallerDigest(id, cfg, files)
	if digest != fmt.Sprintf("%x", sha256.Sum256(body)) {
		t.Fatalf("invalid build digest: %s", digest)
	}
	status := &Status{PipelineID: id, Config: cfg, ScenarioName: "notes", FinalArtifacts: files, Status: StatusCompleted, InstallerSHA256: digest}
	h := NewHandler(WithOrchestrator(&mockOrchestrator{getResult: status, getFound: true}))
	check := func(operation, target string, auth bool, want int) {
		t.Helper()
		req := mux.SetURLVars(httptest.NewRequest("POST", "/", nil), map[string]string{"id": id, "target": target, "operation": operation})
		if auth {
			req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Subject: "reader", Kind: identity.ActorService, Verified: true, Scopes: []string{"scenario-to-desktop:read"}}))
		}
		w := httptest.NewRecorder()
		h.ServePrivateInstaller(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d", operation, target, w.Code, want)
		}
		if want == 200 && (w.Header().Get("X-Vrooli-Artifact-SHA256") != digest || (operation == "download" && w.Body.String() != string(body))) {
			t.Fatalf("stale or wrong installer: %v", w)
		}
	}
	check("download", target, false, 403)
	check("inspect", target, true, 200)
	check("download", target, true, 200)
	check("download", "linux-arm64", true, 410)
	cfg.ArtifactTrustMode = "production"
	check("download", target, true, 410)
	cfg.ArtifactTrustMode = "development-local"
	if err := os.WriteFile(path, []byte("changed bytes"), 0o700); err != nil {
		t.Fatal(err)
	}
	check("download", target, true, 409)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check("inspect", target, true, 410)
}

func TestOnlyPrivateBuildsUseStagedLocalResources(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	t.Setenv("VROOLI_STORAGE_NAMESPACE", "")
	t.Setenv("VROOLI_SCENARIO", "")
	dir := filepath.Join(root, "cache", "vrooli", "scenario-to-desktop", "private-resources", "linux-amd64")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "release-manifest.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := &PipelineConfig{LocationMode: "staging", Platforms: []string{"linux-amd64"}, ArtifactTrustMode: "production"}
	defaultPrivateResources(config)
	if config.ResourceArtifactRoot != "" {
		t.Fatal("production inherited private resource directory")
	}
	config.ArtifactTrustMode = "development-local"
	defaultPrivateResources(config)
	if config.ResourceArtifactRoot != dir {
		t.Fatal("private build missing staged resources")
	}
	config.ResourceArtifactRoot = "custom"
	defaultPrivateResources(config)
	if config.ResourceArtifactRoot != "custom" {
		t.Fatal("replaced explicit resources")
	}
}

func TestPrivateInstallerPerPlatformFileTypesAndDigest(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	t.Setenv("VROOLI_STORAGE_NAMESPACE", "")
	t.Setenv("VROOLI_SCENARIO", "")
	const id = "02c9f343-4fb2-4a30-95d1-499414df4547"
	for target, ext := range map[string]string{"windows-amd64": ".exe", "macos-arm64": ".dmg", "linux-amd64": ".AppImage"} {
		cfg := &PipelineConfig{ScenarioName: "demo", LocationMode: "staging", ArtifactTrustMode: "development-local", Platforms: []string{target}}
		_, dir := resolvePipelineOutputPaths(cfg, "/scenarios/demo", id, "")
		path := filepath.Join(dir, "dist-electron", "demo"+ext)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("installer"), 0600); err != nil {
			t.Fatal(err)
		}
		digest, size := privateInstallerDigest(id, cfg, map[string]string{target: path})
		if digest == "" {
			t.Fatalf("%s installer unavailable", target)
		}
		if err := os.Rename(path, path+".txt"); err != nil {
			t.Fatal(err)
		}
		if got, _ := privateInstallerDigest(id, cfg, map[string]string{target: path + ".txt"}); got != "" {
			t.Fatal("non-installer exposed")
		}
		status := &Status{PipelineID: id, Config: cfg, ScenarioName: "demo", Status: StatusCompleted, InstallerSHA256: digest, InstallerBytes: size}
		owner := NewConnectService(NewHandler(WithOrchestrator(&mockOrchestrator{getResult: status, getFound: true})))
		reply, err := owner.Get(t.Context(), connect.NewRequest(&pipelinev1.PipelineGetRequest{PipelineId: id}))
		if err != nil || reply.Header().Get("X-Vrooli-Artifact-SHA256") != digest || reply.Header().Get("X-Vrooli-Artifact-Bytes") != "9" {
			t.Fatalf("missing recorded digest for %s: %v", target, err)
		}
	}
}
