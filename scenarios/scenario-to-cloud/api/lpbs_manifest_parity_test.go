package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scenario-to-cloud/bundle"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/manifest"
	"scenario-to-cloud/release"
)

// deployedConfigurationDigest is the nonsecret configuration digest of the
// configuration `vrooli.com` serves. It is the digest recorded by the release
// that is live on the deployment record (WS-52 §3d/§3e, release 6c6b4f6f…),
// and it equals the digest of the deployment record's own manifest with the
// schema-illegal `dependencies.closure_digest` binding removed. The repository
// manifest must reproduce it: a pinned release then ships the deployed
// configuration, so promoting one is a code-only change that cannot re-route
// the domain or change the closure.
const deployedConfigurationDigest = "0e71e16a638342bb2c66671cb58f64f7a9c0314f578d7353708de74e41c44f63"

// TestLandingPageBusinessSuiteManifestDescribesProduction is the regression
// test for the divergence that made a pinned release a re-route landmine: the
// repository manifest declared ports 18080/20080, bundled data-backup-manager
// and kopia, while production serves 3001/3000 with the closure
// [ai-gateway, landing-page-business-suite, vrooli-autoheal, vrooli-bridge] and
// the resource [postgres]. A release built from the repository manifest would
// have re-routed vrooli.com and started Data Backup Manager.
func TestLandingPageBusinessSuiteManifestDescribesProduction(t *testing.T) {
	repoRoot, err := bundle.FindRepoRootFromCWD()
	if err != nil {
		t.Skipf("repository root unavailable: %v", err)
	}
	path := filepath.Join(repoRoot, "scenarios", "landing-page-business-suite", "cloud-manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("scenario manifest unavailable: %v", err)
	}
	var cloudManifest domain.CloudManifest
	if err := json.Unmarshal(raw, &cloudManifest); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}

	if cloudManifest.Ports["api"] != 3001 || cloudManifest.Ports["ui"] != 3000 {
		t.Fatalf("ports = %v, want the deployed api 3001 / ui 3000", cloudManifest.Ports)
	}
	wantScenarios := []string{"ai-gateway", "landing-page-business-suite", "vrooli-autoheal", "vrooli-bridge"}
	if got := strings.Join(cloudManifest.Bundle.Scenarios, ","); got != strings.Join(wantScenarios, ",") {
		t.Fatalf("bundle.scenarios = %v, want %v", cloudManifest.Bundle.Scenarios, wantScenarios)
	}
	if got := strings.Join(cloudManifest.Bundle.Resources, ","); got != "postgres" {
		t.Fatalf("bundle.resources = %v, want [postgres]", cloudManifest.Bundle.Resources)
	}
	if got := strings.Join(cloudManifest.Dependencies.Resources, ","); got != "postgres" {
		t.Fatalf("dependencies.resources = %v, want [postgres]", cloudManifest.Dependencies.Resources)
	}
	if got := strings.Join(cloudManifest.Dependencies.Scenarios, ","); got != "landing-page-business-suite" {
		t.Fatalf("dependencies.scenarios = %v, want [landing-page-business-suite]", cloudManifest.Dependencies.Scenarios)
	}
	// vrooli-bridge ships its source (the landing-page API module replaces it)
	// but stays out of the activation closure, which is the shape production
	// runs.
	if !contains(cloudManifest.Dependencies.DeselectOptional, "vrooli-bridge") {
		t.Fatal("vrooli-bridge must stay deselected from the activation closure")
	}
	// The scheduled-backup plan and Data Backup Manager are a deliberate next
	// change, documented in docs/cloud-reconciliation.md. Activating them here
	// would add a data.schedule action and move the deployed configuration.
	if cloudManifest.Backup != nil {
		t.Fatalf("the scheduled-backup plan must not be active in this closure: %+v", cloudManifest.Backup)
	}
	for _, value := range append(append([]string{}, cloudManifest.Dependencies.Scenarios...), cloudManifest.Bundle.Scenarios...) {
		if value == "data-backup-manager" {
			t.Fatal("data-backup-manager must not be part of the deployed closure")
		}
	}
	for _, value := range append(append([]string{}, cloudManifest.Dependencies.Resources...), cloudManifest.Bundle.Resources...) {
		if value == "kopia" {
			t.Fatal("kopia must not be part of the deployed closure")
		}
	}

	normalized, issues := manifest.ValidateAndNormalize(cloudManifest)
	for _, issue := range issues {
		if issue.Severity == domain.SeverityError {
			t.Fatalf("the manifest is invalid: %s: %s", issue.Path, issue.Message)
		}
	}
	digest, err := release.ConfigurationDigest(normalized)
	if err != nil {
		t.Fatal(err)
	}
	if digest != deployedConfigurationDigest {
		t.Fatalf("configuration digest = %s, want the deployed %s\n"+
			"the repository manifest must describe the configuration production serves, or a pinned release re-configures it",
			digest, deployedConfigurationDigest)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == want {
			return true
		}
	}
	return false
}
