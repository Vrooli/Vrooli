package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func localManifestGenerator(url string) *DeploymentManagerGenerator {
	return NewDeploymentManagerGenerator(WithDeploymentManagerURLResolver(func(context.Context) (string, error) { return url, nil }))
}

func TestDeploymentManagerGeneratorExportsRequestAndWritesReturnedManifest(t *testing.T) {
	var request bundleExportRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/bundles/export" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request = %s %s content-type=%q", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_ = json.NewEncoder(w).Encode(bundleExportResponse{Status: "ok", Schema: "v1", Manifest: map[string]any{"scenario": "hello-desktop", "services": []any{"api"}}})
	}))
	defer server.Close()
	outputDir := t.TempDir()
	path, err := localManifestGenerator(server.URL).GenerateManifest(context.Background(), "hello-desktop", outputDir, resourcedeployment.ArtifactTrustDevelopmentLocal)
	if err != nil {
		t.Fatalf("GenerateManifest(): %v", err)
	}
	if request.Scenario != "hello-desktop" || request.Tier != "tier-2-desktop" || request.IncludeSecrets == nil || *request.IncludeSecrets || request.StageBundle || request.OutputDir != outputDir {
		t.Fatalf("export request = %#v", request)
	}
	if request.ArtifactTrustMode != string(resourcedeployment.ArtifactTrustDevelopmentLocal) {
		t.Fatalf("artifact trust mode = %q", request.ArtifactTrustMode)
	}
	if path != filepath.Join(outputDir, "bundle.json") {
		t.Fatalf("manifest path = %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil || !json.Valid(data) || string(data) == "" {
		t.Fatalf("written manifest = %q, %v", data, err)
	}
}

func TestDeploymentManagerGeneratorUsesProvidedPathAndReportsFailures(t *testing.T) {
	t.Run("provided manifest path", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(bundleExportResponse{ManifestPath: "/remote/bundle.json"})
		}))
		defer server.Close()
		path, err := localManifestGenerator(server.URL).GenerateManifest(context.Background(), "hello", t.TempDir(), resourcedeployment.ArtifactTrustProduction)
		if err != nil || path != "/remote/bundle.json" {
			t.Fatalf("GenerateManifest() = %q, %v", path, err)
		}
	})
	for _, check := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"http failure", http.StatusBadGateway, "upstream unavailable", "returned status 502"},
		{"invalid json", http.StatusOK, "not-json", "failed to parse response"},
		{"missing manifest", http.StatusOK, `{}`, "returned no manifest"},
	} {
		t.Run(check.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(check.status)
				_, _ = w.Write([]byte(check.body))
			}))
			defer server.Close()
			_, err := localManifestGenerator(server.URL).GenerateManifest(context.Background(), "hello", t.TempDir(), resourcedeployment.ArtifactTrustProduction)
			if err == nil || !strings.Contains(err.Error(), check.want) {
				t.Fatalf("error = %v, want %q", err, check.want)
			}
		})
	}
	resolverErr := errors.New("discovery unavailable")
	generator := NewDeploymentManagerGenerator(WithDeploymentManagerURLResolver(func(context.Context) (string, error) { return "", resolverErr }))
	if _, err := generator.GenerateManifest(context.Background(), "hello", t.TempDir(), resourcedeployment.ArtifactTrustProduction); !errors.Is(err, resolverErr) {
		t.Fatalf("resolver error = %v", err)
	}
}

func TestGeneratedCatalogIncludesOnlyLocalOwners(t *testing.T) {
	const app = "scenario-to-desktop"
	path := filepath.Join(t.TempDir(), "bundle.json")
	data := []byte(`{"catalog_requirements":["catalog/resources/runner", "catalog/scenarios/scenario-to-desktop"],
		"peers":[{"scenario":"device-control","bundle_policy":"embed"},{"scenario":"external","bundle_policy":"discover"}]}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	g := &DeploymentManagerGenerator{}
	for i := 0; i < 2; i++ {
		if err := g.requireScenarioServiceManifest(path, app); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Requirements []string `json:"catalog_requirements"`
	}
	if err := json.Unmarshal(got, &catalog); err != nil {
		t.Fatal(err)
	}
	if strings.Join(catalog.Requirements, ",") != "catalog/resources/runner,catalog/scenarios/scenario-to-desktop,catalog/scenarios/device-control" {
		t.Fatalf("service manifest selection: %v", catalog.Requirements)
	}
	for _, invalid := range []string{"../owner", "other/owner", ".", "/tmp", "C:private"} {
		unsafe := strings.Replace(string(data), "device-control", invalid, 1)
		if err := os.WriteFile(path, []byte(unsafe), 0600); err != nil {
			t.Fatal(err)
		}
		if err := g.requireScenarioServiceManifest(path, app); err == nil {
			t.Fatalf("accepted invalid catalog owner %q", invalid)
		}
	}
}
