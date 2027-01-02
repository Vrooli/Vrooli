package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"scenario-to-cloud/bundle"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/manifest"
)

func TestMiniVrooliBundleSpec_IncludesAutohealAndPackagesAndFiltersScenariosResources(t *testing.T) {
	// [REQ:STC-P0-002] deterministic mini-Vrooli tarball include/exclude rules
	repoRoot := t.TempDir()
	writeRepoContractFixture(t, repoRoot)

	mkdir(t, repoRoot, "scripts")
	mkdir(t, repoRoot, "api")
	mkdir(t, repoRoot, "src")
	writeFile(t, repoRoot, "go.work", "go 1.23\n")
	writeFile(t, repoRoot, "package.json", "{}\n")

	writeFile(t, repoRoot, "packages/pkg-a/README.md", "pkg-a\n")

	writeFile(t, repoRoot, "scenarios/app-a/README.md", "app-a\n")
	writeFile(t, repoRoot, "scenarios/app-a/.vrooli/service.json", `{"environment":{"CATALOG_PATH":".vrooli/plans.json"}}`)
	writeFile(t, repoRoot, "scenarios/app-a/.vrooli/plans.json", `{"bundle":{"bundle_key":"app-a"},"plans":[]}`)
	writeFile(t, repoRoot, "scenarios/app-a/api/app-a-api", "generated API binary")
	writeFile(t, repoRoot, "scenarios/app-a/api/api", "ad hoc API binary")
	writeFile(t, repoRoot, "scenarios/app-a/api/coverage.out", "coverage profile")
	writeFile(t, repoRoot, "scenarios/app-a/api/app-a-api.freshness.json", "build freshness")
	writeFile(t, repoRoot, ".vrooli/build/generated-binary", "local build output")
	writeFile(t, repoRoot, ".vrooli/work/research-run.json", "local work evidence")
	writeFile(t, repoRoot, ".vrooli/tmp/test-cache.bin", "temporary output")
	writeFile(t, repoRoot, "packages/proto/.runtime-artifacts/snapshot.bin", "generated proto cache")
	writeFile(t, repoRoot, "scenarios/app-b/README.md", "app-b\n")
	writeFile(t, repoRoot, "scenarios/vrooli-autoheal/README.md", "autoheal\n")
	writeFile(t, repoRoot, "scenarios/vrooli-autoheal/.vrooli/service.json", `{"service":{"name":"vrooli-autoheal"},"components":{"api":{},"ui":{}}}`)

	writeFile(t, repoRoot, "resources/postgres/README.md", "pg\n")
	writeFile(t, repoRoot, "resources/postgres/cli/start.sh", "#!/usr/bin/env bash\necho start\n")
	writeFile(t, repoRoot, "resources/redis/README.md", "redis\n")

	m := domain.CloudManifest{
		Version: "1.0.0",
		Target:  domain.ManifestTarget{Type: "vps", VPS: &domain.ManifestVPS{Host: "203.0.113.10"}},
		Scenario: domain.ManifestScenario{
			ID: "app-a",
		},
		Dependencies: domain.ManifestDependencies{
			Scenarios: []string{"app-a"},
			Resources: []string{"postgres"},
		},
		Bundle: domain.ManifestBundle{
			IncludePackages: true,
			IncludeAutoheal: true,
			Scenarios:       []string{"app-a", "vrooli-autoheal"},
		},
		Ports: domain.ManifestPorts{"ui": 3000, "api": 3001, "ws": 3002},
		Edge:  domain.ManifestEdge{Domain: "example.com", Caddy: domain.ManifestCaddy{Enabled: true, Email: "ops@example.com"}},
	}
	m.Dependencies.Analyzer.Tool = "scenario-dependency-analyzer"

	normalized, issues := manifest.ValidateAndNormalize(m)
	// Warnings about missing resources are expected since the test uses a temp directory
	// and manifest.ValidateAndNormalize looks for service.json in the real repo.
	// Only fail on blocking errors that would prevent bundling.
	for _, issue := range issues {
		if issue.Severity == domain.SeverityError {
			t.Fatalf("unexpected error: %+v", issue)
		}
	}

	spec, err := bundle.MiniVrooliBundleSpec(repoRoot, normalized)
	if err != nil {
		t.Fatalf("MiniVrooliBundleSpec: %v", err)
	}
	if !manifest.Contains(spec.IncludeRoots, "packages") {
		t.Fatalf("expected packages to be included")
	}
	if !manifest.Contains(spec.IncludeRoots, filepath.ToSlash("scenarios/app-a")) {
		t.Fatalf("expected scenarios/app-a to be included: %v", spec.IncludeRoots)
	}
	if manifest.Contains(spec.IncludeRoots, filepath.ToSlash("scenarios/app-b")) {
		t.Fatalf("did not expect scenarios/app-b to be included: %v", spec.IncludeRoots)
	}
	if !manifest.Contains(spec.IncludeRoots, filepath.ToSlash("scenarios/vrooli-autoheal")) {
		t.Fatalf("expected scenarios/vrooli-autoheal to be included")
	}
	if !manifest.Contains(spec.IncludeRoots, filepath.ToSlash("resources/postgres")) {
		t.Fatalf("expected resources/postgres to be included")
	}
	if manifest.Contains(spec.IncludeRoots, filepath.ToSlash("resources/redis")) {
		t.Fatalf("did not expect resources/redis to be included")
	}
	content, err := bundle.ContentManifest(repoRoot, spec)
	if err != nil {
		t.Fatalf("ContentManifest: %v", err)
	}
	for _, entry := range content {
		switch entry.Path {
		case "scenarios/app-a/api/app-a-api", "scenarios/app-a/api/api",
			"scenarios/app-a/api/coverage.out", "scenarios/app-a/api/app-a-api.freshness.json",
			".vrooli/build/generated-binary", ".vrooli/work/research-run.json",
			".vrooli/tmp/test-cache.bin", "packages/proto/.runtime-artifacts/snapshot.bin":
			t.Errorf("generated runtime artifact %q must not enter a deployment bundle", entry.Path)
		}
	}
}

func TestWriteDeterministicTarGz_IsReproducibleAndRelative(t *testing.T) {
	// [REQ:STC-P0-008] tarball is reproducible and self-contained (no absolute paths)
	repoRoot := t.TempDir()
	writeRepoContractFixture(t, repoRoot)
	writeFile(t, repoRoot, "packages/pkg-a/README.md", "pkg-a\n")
	writeFile(t, repoRoot, "scenarios/app-a/README.md", "app-a\n")
	writeFile(t, repoRoot, "scenarios/vrooli-autoheal/README.md", "autoheal\n")
	writeFile(t, repoRoot, "scenarios/vrooli-autoheal/.vrooli/service.json", `{"service":{"name":"vrooli-autoheal"},"components":{"api":{},"ui":{}}}`)
	writeFile(t, repoRoot, "resources/postgres/README.md", "pg\n")
	writeFile(t, repoRoot, "resources/postgres/cli/start.sh", "#!/usr/bin/env bash\necho start\n")

	m := domain.CloudManifest{
		Version: "1.0.0",
		Target:  domain.ManifestTarget{Type: "vps", VPS: &domain.ManifestVPS{Host: "203.0.113.10"}},
		Scenario: domain.ManifestScenario{
			ID: "app-a",
		},
		Dependencies: domain.ManifestDependencies{
			Scenarios: []string{"app-a"},
			Resources: []string{"postgres"},
		},
		Bundle: domain.ManifestBundle{
			IncludePackages: true,
			IncludeAutoheal: true,
			Scenarios:       []string{"app-a", "vrooli-autoheal"},
			Resources:       []string{"postgres"},
		},
		Ports: domain.ManifestPorts{"ui": 3000, "api": 3001, "ws": 3002},
		Edge:  domain.ManifestEdge{Domain: "example.com", Caddy: domain.ManifestCaddy{Enabled: true, Email: "ops@example.com"}},
	}

	spec, err := bundle.MiniVrooliBundleSpec(repoRoot, m)
	if err != nil {
		t.Fatalf("MiniVrooliBundleSpec: %v", err)
	}

	b1 := buildTarBytes(t, repoRoot, spec)
	b2 := buildTarBytes(t, repoRoot, spec)
	if sha(b1) != sha(b2) {
		t.Fatalf("expected deterministic tarball; sha1=%s sha2=%s", sha(b1), sha(b2))
	}

	entries := tarEntries(t, b1)
	for _, name := range entries {
		if strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
			t.Fatalf("tar entry not self-contained: %q", name)
		}
	}
	if !manifest.Contains(entries, "packages/pkg-a/README.md") {
		t.Fatalf("expected packages entry, got: %v", entries)
	}
	if !manifest.Contains(entries, "scenarios/app-a/README.md") {
		t.Fatalf("expected scenario entry, got: %v", entries)
	}
	if !manifest.Contains(entries, "scenarios/vrooli-autoheal/README.md") {
		t.Fatalf("expected autoheal entry, got: %v", entries)
	}
	if !manifest.Contains(entries, ".vrooli/cloud/manifest.json") {
		t.Fatalf("expected manifest embedded in bundle")
	}
	if !manifest.Contains(entries, ".vrooli/cloud/bundle-metadata.json") {
		t.Fatalf("expected bundle metadata embedded in bundle")
	}
	if !manifest.Contains(entries, "resources/postgres/cli/start.sh") {
		t.Fatalf("resource lifecycle CLI must be present in the deployment bundle")
	}
}

func TestMiniVrooliBundleSpec_GeneratesNativeMiniRootManifest(t *testing.T) {
	// [REQ:STC-P0-002] mini-Vrooli bundle should emit a native root manifest without legacy host-setup wiring
	repoRoot := t.TempDir()
	writeRepoContractFixture(t, repoRoot)
	writeFile(t, repoRoot, "scenarios/vrooli-autoheal/.vrooli/service.json", `{"service":{"name":"vrooli-autoheal"},"components":{"api":{},"ui":{}}}`)
	writeFile(t, repoRoot, "scenarios/app-a/.vrooli/service.json", `{"environment":{"CATALOG_PATH":".vrooli/plans.json"}}`)
	writeFile(t, repoRoot, ".vrooli/service.json", `{
  "version": "2.0.0",
  "lifecycle": {
    "setup": {
      "steps": [
        { "name": "legacy-bootstrap", "run": "echo bootstrap" }
      ]
    }
  }
}`)

	m := domain.CloudManifest{
		Version: "1.0.0",
		Target:  domain.ManifestTarget{Type: "vps", VPS: &domain.ManifestVPS{Host: "203.0.113.10"}},
		Scenario: domain.ManifestScenario{
			ID: "app-a",
		},
		Dependencies: domain.ManifestDependencies{
			Scenarios: []string{"app-a"},
			Resources: []string{"postgres"},
		},
		Bundle: domain.ManifestBundle{
			IncludePackages: true,
			IncludeAutoheal: true,
			Scenarios:       []string{"app-a", "vrooli-autoheal"},
			Resources:       []string{"postgres"},
		},
		Ports: domain.ManifestPorts{"ui": 3000, "api": 3001, "ws": 3002},
		Edge:  domain.ManifestEdge{Domain: "example.com", Caddy: domain.ManifestCaddy{Enabled: true, Email: "ops@example.com"}},
	}

	spec, err := bundle.MiniVrooliBundleSpec(repoRoot, m)
	if err != nil {
		t.Fatalf("MiniVrooliBundleSpec: %v", err)
	}

	b := buildTarBytes(t, repoRoot, spec)
	serviceBytes := tarEntryBytes(t, b, ".vrooli/service.json")
	if len(serviceBytes) == 0 {
		t.Fatalf("expected .vrooli/service.json to be embedded/overridden")
	}
	deletedSetupPath := "scripts/lib/" + "setup.sh"

	var doc map[string]interface{}
	if err := json.Unmarshal(serviceBytes, &doc); err != nil {
		t.Fatalf("service.json parse: %v", err)
	}

	dependenciesAny, ok := doc["dependencies"]
	if !ok {
		t.Fatalf("service.json missing dependencies")
	}
	dependencies, ok := dependenciesAny.(map[string]interface{})
	if !ok {
		t.Fatalf("service.json dependencies unexpected type")
	}
	resourcesAny, ok := dependencies["resources"]
	if !ok {
		t.Fatalf("service.json dependencies missing resources")
	}
	resources, ok := resourcesAny.(map[string]interface{})
	if !ok {
		t.Fatalf("service.json dependencies.resources unexpected type")
	}

	getBoolField := func(id, field string) (bool, bool) {
		v, ok := resources[id]
		if !ok {
			return false, false
		}
		m, ok := v.(map[string]interface{})
		if !ok {
			return false, false
		}
		b, ok := m[field].(bool)
		return b, ok
	}

	if enabled, ok := getBoolField("postgres", "enabled"); !ok || !enabled {
		t.Fatalf("expected postgres enabled, got: %v", resources["postgres"])
	}
	if required, ok := getBoolField("postgres", "required"); !ok || !required {
		t.Fatalf("expected postgres required, got: %v", resources["postgres"])
	}
	if _, exists := resources["redis"]; exists {
		t.Fatalf("did not expect redis in generated mini manifest, got: %v", resources["redis"])
	}
	if strings.Contains(string(serviceBytes), deletedSetupPath) {
		t.Fatalf("did not expect deleted host setup script reference in generated service.json: %s", string(serviceBytes))
	}
	if strings.Contains(string(serviceBytes), "legacy-bootstrap") {
		t.Fatalf("did not expect source setup steps to leak into generated service.json: %s", string(serviceBytes))
	}
	if !strings.Contains(string(serviceBytes), `"CATALOG_PATH": ".vrooli/plans.json"`) {
		t.Fatalf("expected scenario environment in generated service.json: %s", string(serviceBytes))
	}
	lifecycleAny, ok := doc["lifecycle"]
	if !ok {
		t.Fatalf("service.json missing lifecycle")
	}
	lifecycle, ok := lifecycleAny.(map[string]interface{})
	if !ok {
		t.Fatalf("service.json lifecycle unexpected type")
	}
	setupAny, ok := lifecycle["setup"]
	if !ok {
		t.Fatalf("service.json lifecycle missing setup")
	}
	setupMap, ok := setupAny.(map[string]interface{})
	if !ok {
		t.Fatalf("service.json lifecycle.setup unexpected type")
	}
	steps, ok := setupMap["steps"].([]interface{})
	if !ok {
		t.Fatalf("service.json lifecycle.setup.steps unexpected type")
	}
	if len(steps) != 0 {
		t.Fatalf("expected generated setup steps to be empty, got: %#v", steps)
	}
}

func TestMiniVrooliBundleSpec_ManifestOmitsSecrets(t *testing.T) {
	repoRoot := t.TempDir()
	writeRepoContractFixture(t, repoRoot)
	writeFile(t, repoRoot, "scenarios/app-a/README.md", "app-a\n")

	m := domain.CloudManifest{
		Version: "1.0.0",
		Target:  domain.ManifestTarget{Type: "vps", VPS: &domain.ManifestVPS{Host: "203.0.113.10"}},
		Scenario: domain.ManifestScenario{
			ID: "app-a",
		},
		Dependencies: domain.ManifestDependencies{
			Scenarios: []string{"app-a"},
		},
		Bundle: domain.ManifestBundle{
			Scenarios: []string{"app-a"},
		},
		Edge: domain.ManifestEdge{Domain: "example.com", Caddy: domain.ManifestCaddy{Enabled: true}},
		Secrets: &domain.ManifestSecrets{
			BundleSecrets: []domain.BundleSecretPlan{
				{
					ID:    "postgres-password",
					Class: "per_install_generated",
					Target: domain.BundleSecretTarget{
						Type: "env",
						Name: "POSTGRES_PASSWORD",
					},
				},
			},
			Summary: domain.SecretsSummary{TotalSecrets: 1, PerInstallGenerated: 1},
		},
	}

	spec, err := bundle.MiniVrooliBundleSpec(repoRoot, m)
	if err != nil {
		t.Fatalf("MiniVrooliBundleSpec: %v", err)
	}

	manifestBytes, ok := spec.ExtraFiles[".vrooli/cloud/manifest.json"]
	if !ok {
		t.Fatalf("expected embedded manifest file")
	}

	var embedded domain.CloudManifest
	if err := json.Unmarshal(manifestBytes, &embedded); err != nil {
		t.Fatalf("parse embedded manifest: %v", err)
	}
	if embedded.Secrets != nil {
		t.Fatalf("expected embedded manifest secrets to be omitted")
	}
}

func TestMiniVrooliBundleSpec_EmbedsTrimmedGoWork(t *testing.T) {
	// [REQ:STC-P0-002] mini-Vrooli bundle must not ship a go.work that references stripped modules.
	repoRoot := t.TempDir()
	writeRepoContractFixture(t, repoRoot)
	writeFile(t, repoRoot, "scenarios/vrooli-autoheal/.vrooli/service.json", `{"service":{"name":"vrooli-autoheal"},"components":{"api":{},"ui":{}}}`)

	writeFile(t, repoRoot, "go.work", `go 1.25.0

use (
	./packages/proto
	./scenarios/app-a/api
	./scenarios/app-b/api
	./scenarios/vrooli-autoheal/api
)
`)

	writeFile(t, repoRoot, "packages/proto/go.mod", "module example.com/proto\n\ngo 1.23\n")
	writeFile(t, repoRoot, "scenarios/app-a/api/go.mod", "module example.com/app-a\n\ngo 1.23\n")
	writeFile(t, repoRoot, "scenarios/app-b/api/go.mod", "module example.com/app-b\n\ngo 1.23\n")
	writeFile(t, repoRoot, "scenarios/vrooli-autoheal/api/go.mod", "module example.com/autoheal\n\ngo 1.23\n")

	m := domain.CloudManifest{
		Version: "1.0.0",
		Target:  domain.ManifestTarget{Type: "vps", VPS: &domain.ManifestVPS{Host: "203.0.113.10"}},
		Scenario: domain.ManifestScenario{
			ID: "app-a",
		},
		Dependencies: domain.ManifestDependencies{
			Scenarios: []string{"app-a"},
			Resources: []string{},
		},
		Bundle: domain.ManifestBundle{
			IncludePackages: true,
			IncludeAutoheal: true,
			Scenarios:       []string{"app-a", "vrooli-autoheal"},
		},
		Ports: domain.ManifestPorts{"ui": 3000, "api": 3001, "ws": 3002},
		Edge:  domain.ManifestEdge{Domain: "example.com", Caddy: domain.ManifestCaddy{Enabled: true, Email: "ops@example.com"}},
	}

	spec, err := bundle.MiniVrooliBundleSpec(repoRoot, m)
	if err != nil {
		t.Fatalf("MiniVrooliBundleSpec: %v", err)
	}

	b := buildTarBytes(t, repoRoot, spec)
	goWork := string(tarEntryBytes(t, b, "go.work"))
	// The source workspace version is kept while it covers every included
	// module (the fixture root module declares go 1.24.0).
	if !strings.Contains(goWork, "go 1.25.0") {
		t.Fatalf("expected go.work to preserve version, got:\n%s", goWork)
	}
	if !strings.Contains(goWork, "\t./packages/proto") {
		t.Fatalf("expected packages/proto module, got:\n%s", goWork)
	}
	if !strings.Contains(goWork, "\t./scenarios/app-a/api") {
		t.Fatalf("expected app-a module, got:\n%s", goWork)
	}
	if !strings.Contains(goWork, "\t./scenarios/vrooli-autoheal/api") {
		t.Fatalf("expected autoheal module, got:\n%s", goWork)
	}
	if strings.Contains(goWork, "\t./scenarios/app-b/api") {
		t.Fatalf("did not expect stripped module in go.work, got:\n%s", goWork)
	}

	// A workspace may not declare an older go version than a module it uses,
	// so an included module that needs a newer toolchain raises the version.
	writeFile(t, repoRoot, "scenarios/app-a/api/go.mod", "module example.com/app-a\n\ngo 1.26.1\n")
	spec, err = bundle.MiniVrooliBundleSpec(repoRoot, m)
	if err != nil {
		t.Fatalf("MiniVrooliBundleSpec: %v", err)
	}
	if raised := string(tarEntryBytes(t, buildTarBytes(t, repoRoot, spec), "go.work")); !strings.Contains(raised, "go 1.26.1") {
		t.Fatalf("expected go.work raised to the newest module version, got:\n%s", raised)
	}
}

func TestBuildMiniVrooliBundle_Smoke_ProducesSelfContainedMiniRepo(t *testing.T) {
	// [REQ:STC-P0-002] bundle build produces a deployable mini-Vrooli tarball
	// [REQ:STC-P0-008] tarball is self-contained (no excluded dirs, no absolute paths)
	repoRoot := t.TempDir()
	writeRepoContractFixture(t, repoRoot)
	outDir := filepath.Join(t.TempDir(), "out")

	// Minimal repo skeleton for bundling.
	writeFile(t, repoRoot, "go.work", "go 1.23.0\n")
	writeFile(t, repoRoot, ".vrooli/service.json", `{"version":"2.0.0","resources":{"postgres":{"enabled":true},"redis":{"enabled":true}}}`)
	writeFile(t, repoRoot, "cli/install.sh", "#!/usr/bin/env bash\necho installer\n")
	writeFile(t, repoRoot, "scenarios/app-a/README.md", "app-a\n")
	writeFile(t, repoRoot, "scenarios/vrooli-autoheal/README.md", "autoheal\n")
	writeFile(t, repoRoot, "scenarios/vrooli-autoheal/.vrooli/service.json", `{"service":{"name":"vrooli-autoheal"},"components":{"api":{},"ui":{}}}`)
	writeFile(t, repoRoot, "resources/postgres/README.md", "pg\n")
	writeFile(t, repoRoot, "packages/proto/go.mod", "module example.com/proto\n\ngo 1.23\n")
	writeFile(t, repoRoot, "scenarios/app-a/api/go.mod", "module example.com/app-a\n\ngo 1.23\n")
	writeFile(t, repoRoot, "scenarios/app-a/.vrooli/plans.json", `{"bundle":{"bundle_key":"app-a"},"plans":[]}`)

	// Excluded directories should not be shipped.
	writeFile(t, repoRoot, "coverage/should-not-ship.txt", "nope\n")
	writeFile(t, repoRoot, "logs/should-not-ship.txt", "nope\n")

	m := domain.CloudManifest{
		Version: "1.0.0",
		Target:  domain.ManifestTarget{Type: "vps", VPS: &domain.ManifestVPS{Host: "203.0.113.10"}},
		Scenario: domain.ManifestScenario{
			ID: "app-a",
		},
		Dependencies: domain.ManifestDependencies{
			Scenarios: []string{"app-a"},
			Resources: []string{"postgres"},
		},
		Bundle: domain.ManifestBundle{
			IncludePackages: true,
			IncludeAutoheal: true,
			Scenarios:       []string{"app-a", "vrooli-autoheal"},
			Resources:       []string{"postgres"},
		},
		Ports: domain.ManifestPorts{"ui": 3000, "api": 3001, "ws": 3002},
		Edge:  domain.ManifestEdge{Domain: "example.com", Caddy: domain.ManifestCaddy{Enabled: true}},
	}
	m.Dependencies.Analyzer.Tool = "scenario-dependency-analyzer"

	artifact, err := bundle.BuildMiniVrooliBundle(repoRoot, outDir, m)
	if err != nil {
		t.Fatalf("BuildMiniVrooliBundle: %v", err)
	}
	if artifact.Path == "" || artifact.Sha256 == "" || artifact.SizeBytes <= 0 {
		t.Fatalf("unexpected artifact metadata: %+v", artifact)
	}

	b, err := os.ReadFile(artifact.Path)
	if err != nil {
		t.Fatalf("read artifact: %v", err)
	}

	entries := tarEntries(t, b)
	for _, name := range entries {
		if strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
			t.Fatalf("tar entry not self-contained: %q", name)
		}
		if strings.HasPrefix(name, "coverage/") || strings.HasPrefix(name, "logs/") {
			t.Fatalf("expected excluded dirs not to be present, found: %q", name)
		}
	}

	if !manifest.Contains(entries, ".vrooli/cloud/manifest.json") {
		t.Fatalf("expected embedded manifest, entries=%v", entries)
	}
	if !manifest.Contains(entries, ".vrooli/cloud/bundle-metadata.json") {
		t.Fatalf("expected embedded bundle metadata, entries=%v", entries)
	}
	if !manifest.Contains(entries, "scenarios/app-a/.vrooli/plans.json") {
		t.Fatalf("expected scenario pricing catalog, entries=%v", entries)
	}
	if !manifest.Contains(entries, ".vrooli/plans.json") {
		t.Fatalf("expected root deployment pricing catalog, entries=%v", entries)
	}
	if !manifest.Contains(entries, "templates/.keep") {
		t.Fatalf("expected mini-repo root marker directory, entries=%v", entries)
	}
	for _, name := range entries {
		if strings.HasPrefix(name, "cli/") {
			t.Fatalf("did not expect top-level cli tree in bundle, found %q", name)
		}
	}

	goWork := string(tarEntryBytes(t, b, "go.work"))
	if !strings.Contains(goWork, "\t./packages/proto") || !strings.Contains(goWork, "\t./scenarios/app-a/api") {
		t.Fatalf("expected trimmed go.work to include present modules, got:\n%s", goWork)
	}

	serviceBytes := tarEntryBytes(t, b, ".vrooli/service.json")
	if len(serviceBytes) == 0 {
		t.Fatalf("expected .vrooli/service.json to be present")
	}
	if strings.Contains(string(serviceBytes), `"redis":{"enabled":true}`) {
		t.Fatalf("expected non-required resources to be removed from generated mini manifest, got:\n%s", string(serviceBytes))
	}
}

func buildTarBytes(t *testing.T, repoRoot string, spec bundle.MiniBundleSpec) []byte {
	t.Helper()
	var buf bytes.Buffer
	_, err := bundle.WriteDeterministicTarGz(&buf, repoRoot, spec)
	if err != nil {
		t.Fatalf("WriteDeterministicTarGz: %v", err)
	}
	return buf.Bytes()
}

func tarEntries(t *testing.T, b []byte) []string {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer func() { _ = gr.Close() }()

	tr := tar.NewReader(gr)
	var out []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar next: %v", err)
		}
		out = append(out, h.Name)
	}
	sort.Strings(out)
	return out
}

func tarEntryBytes(t *testing.T, b []byte, name string) []byte {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer func() { _ = gr.Close() }()

	tr := tar.NewReader(gr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar next: %v", err)
		}
		if h.Name != name {
			continue
		}
		out, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("tar read: %v", err)
		}
		return out
	}
	return nil
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func mkdir(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, rel), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
}

func writeFile(t *testing.T, root, rel, contents string) {
	t.Helper()
	mkdir(t, root, filepath.Dir(rel))
	if err := os.WriteFile(filepath.Join(root, rel), []byte(contents), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func TestIsExcluded(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		patterns []string
		want     bool
	}{
		// Case 1: **/segment/** patterns
		{
			name:     "node_modules anywhere",
			path:     "scenarios/app/ui/node_modules/react/index.js",
			patterns: []string{"**/node_modules/**"},
			want:     true,
		},
		{
			name:     "git anywhere",
			path:     "scenarios/app/.git/config",
			patterns: []string{"**/.git/**"},
			want:     true,
		},

		// Case 2: prefix/** patterns (no ** in middle)
		{
			name:     "coverage dir",
			path:     "coverage/report.html",
			patterns: []string{"coverage/**"},
			want:     true,
		},
		{
			name:     "logs dir",
			path:     "scenarios/app/logs/app.log",
			patterns: []string{"scenarios/app/logs/**"},
			want:     true,
		},

		// Case 3: prefix/**/segment/** patterns - THE KEY FIX
		{
			name:     "scenario dist folder",
			path:     "scenarios/landing-page-business-suite/ui/dist/index.html",
			patterns: []string{"scenarios/**/dist/**"},
			want:     true,
		},
		{
			name:     "scenario dist nested",
			path:     "scenarios/foo/bar/baz/dist/assets/main.js",
			patterns: []string{"scenarios/**/dist/**"},
			want:     true,
		},
		{
			name:     "resource dist folder",
			path:     "resources/postgres/ui/dist/bundle.js",
			patterns: []string{"resources/**/dist/**"},
			want:     true,
		},
		{
			name:     "packages dist NOT excluded by scenario pattern",
			path:     "packages/api-base/dist/index.js",
			patterns: []string{"scenarios/**/dist/**"},
			want:     false,
		},
		{
			name:     "scenario source NOT excluded",
			path:     "scenarios/app/ui/src/App.tsx",
			patterns: []string{"scenarios/**/dist/**"},
			want:     false,
		},

		// Case 4: Simple glob patterns
		{
			name:     "DS_Store",
			path:     "scenarios/app/.DS_Store",
			patterns: []string{"**/.DS_Store"},
			want:     true,
		},

		// Edge cases
		{
			name:     "empty patterns",
			path:     "any/path/file.txt",
			patterns: []string{},
			want:     false,
		},
		{
			name:     "no match",
			path:     "packages/api-base/src/index.ts",
			patterns: []string{"scenarios/**/dist/**", "node_modules/**"},
			want:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := bundle.IsExcluded(tt.path, tt.patterns)
			if got != tt.want {
				t.Errorf("bundle.IsExcluded(%q, %v) = %v, want %v", tt.path, tt.patterns, got, tt.want)
			}
		})
	}
}
