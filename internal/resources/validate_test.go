package resources

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
)

func newValidationProject(t *testing.T, registeredResource string, manifest manifestpkg.ResourceManifest) (string, *Controller) {
	t.Helper()
	root, home := t.TempDir(), t.TempDir()
	testscenario.WriteProjectResourceConfig(t, root, registeredResource, true)
	testresource.WriteResourceManifest(t, root, manifest.Name, manifest)
	return root, NewController(root, home)
}

func TestValidateResourcesRejectsUnknownManifestField(t *testing.T) {
	root, controller := newValidationProject(t, "fixture", manifestpkg.ResourceManifest{Name: "fixture", Driver: "external-cli", Binary: "bash"})
	path := filepath.Join(root, "resources", "fixture", "resource.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	fields["template"] = "external-cli"
	data, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := controller.ValidateResources("fixture")
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || !strings.Contains(report.Items[0].Issues[0].Message, "unknown_manifest_field") {
		t.Fatalf("expected unknown field issue, got %#v", report)
	}
}

func TestValidateTargetResourceIgnoresUnrelatedMalformedScenario(t *testing.T) {
	root, controller := newValidationProject(t, "fixture", manifestpkg.ResourceManifest{Name: "fixture", Driver: "external-cli", Binary: "bash"})
	testscenario.WriteMalformedScenarioService(t, root, "broken", `{"dependencies": {`)

	targeted, err := controller.ValidateResources("fixture")
	if err != nil {
		t.Fatalf("ValidateResources(fixture): %v", err)
	}
	if !targeted.Passed || targeted.Count != 1 || len(targeted.Items) != 1 || targeted.Items[0].Name != "fixture" {
		t.Fatalf("targeted report = %+v, want only valid fixture resource", targeted)
	}
	if _, err := controller.ValidateResources(""); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("ValidateResources(all) error = %v, want malformed scenario failure", err)
	}
}

func TestValidateResourcesRejectsUnknownDriver(t *testing.T) {
	_, controller := newValidationProject(t, "fixture", manifestpkg.ResourceManifest{Name: "fixture", Driver: "docker-service", Binary: "bash"})
	report, err := controller.ValidateResources("fixture")
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || len(report.Items) != 1 || !strings.Contains(report.Items[0].Issues[0].Message, "unknown_driver") {
		t.Fatalf("expected unknown driver issue, got %#v", report)
	}
	if report.Items[0].Driver != "docker-service" {
		t.Fatalf("invalid driver = %q, want docker-service", report.Items[0].Driver)
	}
}

func TestValidateResourcesRejectsConflictingTestDirectories(t *testing.T) {
	root, controller := newValidationProject(t, "fixture", manifestpkg.ResourceManifest{Name: "fixture", Driver: "external-cli", Binary: "bash"})
	if err := os.Mkdir(filepath.Join(root, "resources", "fixture", "test"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "resources", "fixture", "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	report, err := controller.ValidateResources("fixture")
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || !strings.Contains(issueText(report), "conflicting_test_dir") {
		t.Fatalf("expected conflicting test directory issue, got %#v", report)
	}
}

func TestValidateResourcesRejectsEmptyRequiredDirectory(t *testing.T) {
	root, controller := newValidationProject(t, "fixture", manifestpkg.ResourceManifest{Name: "fixture", Driver: "external-cli", Binary: "bash"})
	if err := os.Remove(filepath.Join(root, "resources", "fixture", "cli", "main.go")); err != nil {
		t.Fatal(err)
	}
	report, err := controller.ValidateResources("fixture")
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || !strings.Contains(issueText(report), "empty_required_dir") {
		t.Fatalf("expected empty required directory issue, got %#v", report)
	}
}

func TestValidateResourcesRejectsDeclaredCLIWithoutModule(t *testing.T) {
	root, controller := newValidationProject(t, "fixture", manifestpkg.ResourceManifest{Name: "fixture", Driver: "external-cli", Binary: "bash"})
	if err := os.RemoveAll(filepath.Join(root, "resources", "fixture", "cli")); err != nil {
		t.Fatal(err)
	}
	report, err := controller.ValidateResources("fixture")
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || !strings.Contains(issueText(report), "cli_declared_without_module") {
		t.Fatalf("expected missing CLI module issue, got %#v", report)
	}
}

func issueText(report ResourceValidationReport) string {
	var messages []string
	for _, item := range report.Items {
		for _, issue := range item.Issues {
			messages = append(messages, issue.Message)
		}
	}
	return strings.Join(messages, "\n")
}

func TestValidateResourcesRejectsRepoLocalDataVolumeSourcesWithoutLegacyMarker(t *testing.T) {
	_, controller := newValidationProject(t, "fixture", manifestpkg.ResourceManifest{
		Name:   "fixture",
		Driver: "external-cli",
		Binary: "bash",
		Runtime: manifestpkg.ResourceRuntime{
			Image: "fixture:1.0.0",
			Volumes: []manifestpkg.ResourceVolume{
				{Source: "${ROOT}/data/resources/fixture/data", Target: "/var/lib/fixture"},
			},
		},
	})

	report, err := controller.ValidateResources("fixture")
	if err != nil {
		t.Fatalf("ValidateResources: %v", err)
	}
	if report.Passed {
		t.Fatal("expected validation to fail for repo-local data volume")
	}
	if len(report.Items) != 1 || len(report.Items[0].Issues) == 0 {
		t.Fatalf("expected validation issues, got %#v", report)
	}
	if got := report.Items[0].Issues[0].Message; !strings.Contains(got, "legacy_repo_data_allowed=true") {
		t.Fatalf("issue = %q, want legacy marker guidance", got)
	}
}

func TestValidateResourcesRejectsResourceAbsentFromRootContract(t *testing.T) {
	_, controller := newValidationProject(t, "other", manifestpkg.ResourceManifest{
		Name: "fixture", Driver: "external-cli", Binary: "bash",
	})

	report, err := controller.ValidateResources("fixture")
	if err != nil {
		t.Fatalf("ValidateResources: %v", err)
	}
	if report.Passed {
		t.Fatal("expected validation to fail for resource absent from root contract")
	}
	for _, issue := range report.Items[0].Issues {
		if strings.Contains(issue.Message, "resource_absent_from_contract") {
			return
		}
	}
	t.Fatalf("missing resource_absent_from_contract issue: %#v", report.Items[0].Issues)
}

func TestValidateResourcesRejectsRepoLocalResourceInstanceSourcesWithoutLegacyMarker(t *testing.T) {
	_, controller := newValidationProject(t, "postgres", manifestpkg.ResourceManifest{
		Name:   "postgres",
		Driver: "external-cli",
		Binary: "bash",
		Runtime: manifestpkg.ResourceRuntime{
			Image: "postgres:16-alpine",
			Volumes: []manifestpkg.ResourceVolume{
				{Source: "resources/postgres/instances/main/data", Target: "/var/lib/postgresql/data"},
			},
		},
	})

	report, err := controller.ValidateResources("postgres")
	if err != nil {
		t.Fatalf("ValidateResources: %v", err)
	}
	if report.Passed {
		t.Fatal("expected validation to fail for repo-local resource instance volume")
	}
	if len(report.Items) != 1 || len(report.Items[0].Issues) == 0 {
		t.Fatalf("expected validation issues, got %#v", report)
	}
	if got := report.Items[0].Issues[0].Message; !strings.Contains(got, "legacy_repo_data_allowed=true") {
		t.Fatalf("issue = %q, want legacy marker guidance", got)
	}
}

func TestValidateResourcesAllowsExplicitLegacyRepoDataVolumeSources(t *testing.T) {
	_, controller := newValidationProject(t, "fixture", manifestpkg.ResourceManifest{
		Name:                  "fixture",
		Driver:                "external-cli",
		Binary:                "bash",
		LegacyRepoDataAllowed: true,
		Runtime: manifestpkg.ResourceRuntime{
			Image: "fixture:1.0.0",
			Volumes: []manifestpkg.ResourceVolume{
				{Source: "${ROOT}/data/resources/fixture/data", Target: "/var/lib/fixture"},
			},
		},
	})

	report, err := controller.ValidateResources("fixture")
	if err != nil {
		t.Fatalf("ValidateResources: %v", err)
	}
	if !report.Passed {
		t.Fatalf("expected explicit legacy marker to pass validation, got %#v", report)
	}
}

func TestValidateResourcesAllowsStorageContextVariablesInDerivedExports(t *testing.T) {
	_, controller := newValidationProject(t, "fixture", manifestpkg.ResourceManifest{
		Name:   "fixture",
		Driver: "external-cli",
		Binary: "fixture-cli",
		EnvironmentExports: manifestpkg.ResourceEnvironmentExports{
			Derived: map[string]manifestpkg.ResourceDerivedTemplate{
				"FIXTURE_DATA_DIR":  {Template: "${VROOLI_DATA}/fixture"},
				"FIXTURE_CACHE_DIR": {Template: "${RESOURCE_CACHE_DIR}/tmp"},
			},
		},
	})

	report, err := controller.ValidateResources("fixture")
	if err != nil {
		t.Fatalf("ValidateResources: %v", err)
	}
	if !report.Passed {
		t.Fatalf("expected storage context variables to validate, got %#v", report)
	}
}

func TestStorageSurfaceIssuesRequiresEntries(t *testing.T) {
	cases := []struct {
		name    string
		storage string
		wantErr bool
	}{
		{name: "absent", storage: "", wantErr: false},
		{name: "conforming", storage: `{"entries":{"data":{"rung":"owned","kind":"dir","regenerable":false}}}`, wantErr: false},
		{name: "empty entries map is a deliberate no-surface claim", storage: `{"entries":{}}`, wantErr: false},
		// The shape android-sdk carried: a hand-rolled object that the shared
		// storageSurface definition does not describe, so no consumer can read it.
		{name: "ad-hoc shape", storage: `{"root":"~/x","byte_budget":20000000000,"retention":"replaceable"}`, wantErr: true},
		{name: "not an object", storage: `"somewhere"`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]json.RawMessage{}
			if tc.storage != "" {
				fields["storage"] = json.RawMessage(tc.storage)
			}
			issues := storageSurfaceIssues(fields)
			if tc.wantErr && len(issues) == 0 {
				t.Fatalf("storageSurfaceIssues(%s) = no issues, want an error", tc.storage)
			}
			if !tc.wantErr && len(issues) != 0 {
				t.Fatalf("storageSurfaceIssues(%s) = %#v, want no issues", tc.storage, issues)
			}
		})
	}
}
