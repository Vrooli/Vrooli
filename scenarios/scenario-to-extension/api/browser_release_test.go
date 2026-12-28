package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	browserextension "github.com/vrooli/vrooli/packages/browserextension-go"
)

func TestBrowserExtensionReleaseAndPolicyHandlersBuy(t *testing.T) {
	env := setupTestDirectory(t)
	defer env.Cleanup()
	configCleanup := setupTestConfig(env)
	defer configCleanup()

	source := filepath.Join(env.TempDir, "release-extension")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"manifest_version":3,"name":"Release Fixture","version":"1.2.3","permissions":["storage"],"optional_permissions":["management"],"host_permissions":["https://example.test/*"]}`
	if err := os.WriteFile(filepath.Join(source, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	metadata := `{"schema_version":1,"channel":"stable","protocol_versions":["1"],"capabilities":["selected-tab-control"],"store_urls":{"chrome":"https://chromewebstore.google.com/detail/example/abc"}}`
	if err := os.WriteFile(filepath.Join(source, browserextension.MetadataFileName), []byte(metadata), 0o644); err != nil {
		t.Fatal(err)
	}
	build := &ExtensionBuild{
		BuildID:       "release-fixture",
		ScenarioName:  "release-fixture",
		TemplateType:  "full",
		Config:        ExtensionConfig{AppName: "Release Fixture", Description: "Fixture", Version: "1.2.3", SourcePath: source},
		Status:        "building",
		ExtensionPath: filepath.Join(env.Config.OutputPath, "release-fixture", "platforms", "extension"),
		CreatedAt:     time.Now(),
	}
	generateExtension(build)
	if build.Status != ExtensionBuildReady {
		t.Fatalf("build status=%s errors=%v", build.Status, build.ErrorLog)
	}
	// Exercise the same handlers after both history expiry and restart.
	state := filepath.Join(t.TempDir(), ".builds.json")
	manager := NewBuildManager(state)
	old := time.Now().Add(-2 * time.Hour)
	build.CompletedAt = &old
	if err := manager.Add(build); err != nil {
		t.Fatal(err)
	}
	manager.Cleanup()
	if manager.Count() != 0 {
		t.Fatal("expired build still in history")
	}
	manager = NewBuildManager(state)
	if _, err := manager.VerifyBrowserExtensionArtifact(build.BuildID, strings.Repeat("0", 64)); err == nil {
		t.Fatal("archived release accepted wrong digest")
	}
	original := buildManager
	buildManager = manager
	defer func() { buildManager = original }()

	download, err := executeRequest(downloadExtensionHandler, HTTPTestRequest{
		Method: http.MethodGet, Path: "/api/v1/extension/download/" + build.BuildID, URLVars: map[string]string{"build_id": build.BuildID},
	})
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(build.ArtifactPath)
	if err != nil {
		t.Fatal(err)
	}
	if download.Code != http.StatusOK || !bytes.Equal(download.Body.Bytes(), want) {
		t.Fatalf("archived release download differs, status %d", download.Code)
	}
	response, err := executeRequest(browserExtensionReleaseHandler, HTTPTestRequest{
		Method:  http.MethodGet,
		Path:    "/api/v1/extension/artifact/" + build.BuildID + "/release?expected_digest=" + build.ArtifactSHA256 + "&chrome_store_url=https%3A%2F%2Fchromewebstore.google.com%2Fdetail%2Foverride%2Fxyz",
		URLVars: map[string]string{"build_id": build.BuildID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK {
		t.Fatalf("release status=%d: %s", response.Code, response.Body.String())
	}
	var release browserextension.ReleaseManifest
	if err := json.Unmarshal(response.Body.Bytes(), &release); err != nil {
		t.Fatal(err)
	}
	if release.Channel != browserextension.ChannelStable || release.Version != "1.2.3" ||
		len(release.ProtocolVersions) != 1 || release.ProtocolVersions[0] != "1" ||
		len(release.Capabilities) != 1 || release.Capabilities[0] != "selected-tab-control" ||
		release.StoreURLs["chrome"] != "https://chromewebstore.google.com/detail/override/xyz" ||
		strings.Join(release.OptionalPermissions, ",") != "management" ||
		strings.Join(release.Permissions, ",") != "storage" ||
		strings.Join(release.HostPermissions, ",") != "https://example.test/*" {
		t.Fatalf("release manifest = %#v", release)
	}

	policyResponse, err := executeRequest(browserExtensionPolicyHandler, HTTPTestRequest{
		Method:  http.MethodGet,
		Path:    "/api/v1/extension/artifact/" + build.BuildID + "/policy?expected_digest=" + build.ArtifactSHA256 + "&browser=edge",
		URLVars: map[string]string{"build_id": build.BuildID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if policyResponse.Code != http.StatusOK {
		t.Fatalf("policy status=%d: %s", policyResponse.Code, policyResponse.Body.String())
	}
	var policy browserextension.PolicyDocument
	if err := json.Unmarshal(policyResponse.Body.Bytes(), &policy); err != nil {
		t.Fatal(err)
	}
	setting := policy.ExtensionSettings[release.ExtensionID]
	if setting.InstallationMode != "force_installed" || setting.UpdateURL != browserextension.EdgeStoreUpdateURL {
		t.Fatalf("policy = %#v", policy)
	}

	badRelease, err := executeRequest(browserExtensionReleaseHandler, HTTPTestRequest{
		Method:  http.MethodGet,
		Path:    "/api/v1/extension/artifact/" + build.BuildID + "/release?expected_digest=" + build.ArtifactSHA256 + "&chrome_store_url=http%3A%2F%2Fexample.com%2Fstore",
		URLVars: map[string]string{"build_id": build.BuildID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if badRelease.Code != http.StatusBadRequest {
		t.Fatalf("insecure store URL status = %d", badRelease.Code)
	}
}

func TestFailedArchivePreservesBuild(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, ".builds.json")
	manager := NewBuildManager(state)
	old := time.Now().Add(-2 * time.Hour)
	build := &ExtensionBuild{BuildID: "retain", Status: ExtensionBuildReady, ArtifactPath: "release.zip", CompletedAt: &old}
	if err := manager.Add(build); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".releases"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	manager.Cleanup()
	if manager.Count() != 1 || NewBuildManager(state).Count() != 1 {
		t.Fatal("failed archive discarded the only receipt")
	}
}
