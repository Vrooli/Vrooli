package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
)

func TestDiscoverManifestAnatomyUsesCanonicalSlugAndSafeDeclarations(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	testresource.WriteExternalCLIResourceFixture(t, fixture.Root, "qdrant", "#!/bin/sh\nexit 0\n", func(m *manifestpkg.ResourceManifest) {
		m.Name = "vector-store"
		m.PlainName = "Vectors"
		m.Privilege = "user"
		m.Bundling = "host-required"
		m.Requirements = manifestpkg.ResourceRequirements{Class: "general", Weight: 1, RAMMB: 256, DiskMB: 512, Source: "estimated", Confidence: "low"}
		m.Platforms = manifestpkg.ResourcePlatforms{Linux: "supported"}
		m.Ports = []manifestpkg.ResourcePort{{Name: "http", Host: 6333, Container: 6333, Protocol: "tcp"}}
		m.HealthChecks = []manifestpkg.ResourceHealthCheck{{Type: "http", Target: "http://localhost:6333/health", Headers: map[string]string{"Authorization": "secret"}, ExpectedStatus: []int{200}}}
		m.Runtime = manifestpkg.ResourceRuntime{Image: "qdrant:fixture", Env: map[string]string{"TOKEN": "secret"}, Volumes: []manifestpkg.ResourceVolume{{Source: "data", Target: "/var/lib/qdrant"}}, MemoryLimit: "2g"}
	})

	report, err := New(fixture.Root).DiscoverManifestAnatomy(DiscoverOptions{})
	if err != nil {
		t.Fatalf("DiscoverManifestAnatomy: %v", err)
	}
	if len(report.Failures) != 0 || len(report.Items) != 1 {
		t.Fatalf("report = %+v", report)
	}
	item := report.Items[0]
	if item.ResourceID != "qdrant" || item.ManifestName != "vector-store" || item.IdentityConsistent {
		t.Fatalf("catalog ID/name mismatch was hidden: %+v", item)
	}
	if len(item.Ports) != 1 || item.Ports[0].Host != 6333 || len(item.HealthChecks) != 1 || !item.HealthChecks[0].TargetDeclared {
		t.Fatalf("declared port/health anatomy missing: %+v", item)
	}
	if item.Runtime.VolumeCount != 1 || !item.Runtime.ImageDeclared || !item.Runtime.MemoryLimitDeclared {
		t.Fatalf("runtime shape missing: %+v", item.Runtime)
	}
	if item.PlainName != "Vectors" || item.Privilege != "user" || item.Bundling != "host-required" || item.Requirements.DiskMB != 512 || item.Platforms.Linux != "supported" {
		t.Fatalf("catalog projection missing public fields: %+v", item)
	}
	if item.SourcePath != "resources/qdrant/resource.json" || !strings.HasPrefix(item.Fingerprint, "sha256:") {
		t.Fatalf("source provenance missing: %+v", item)
	}
	encoded, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "TOKEN") || strings.Contains(string(encoded), "localhost") {
		t.Fatalf("sensitive literal leaked into anatomy: %s", encoded)
	}
}

func TestDiscoverManifestAnatomyKeepsMalformedFilesVisible(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	dir := filepath.Join(fixture.Root, "resources", "broken")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resource.json"), []byte(`{"name":"broken","driver":`), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := New(fixture.Root).DiscoverManifestAnatomy(DiscoverOptions{})
	if err != nil {
		t.Fatalf("DiscoverManifestAnatomy: %v", err)
	}
	if len(report.Items) != 0 || len(report.Failures) != 1 || report.Failures[0].Name != "broken" || report.Failures[0].Stage != "load_manifest" {
		t.Fatalf("malformed manifest was silently dropped: %+v", report)
	}
}
