package search

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/workflows"
)

func TestSearchTestSetupKeepsFixtureProvenanceAndHealthUnknown(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"bas/registry.json":                     `{"scenario":"sample","playbooks":[{"file":"bas/cases/restore.json","order":"02.01","fixtures":["restore-display-mode"],"reset":"full"}]}`,
		"bas/cases/restore.json":                `{"metadata":{"name":"Restore display mode","labels":{"execution_mode":"observer"}},"setup":{"nodes":[]}}`,
		"bas/actions/restore-display-mode.json": `{"metadata":{"name":"Restore display mode fixture"}}`,
		"bas/fixtures/display.json":             `{"mode":"tabs"}`,
		"bas/seeds/seed.go":                     "package seeds\n",
	}
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	catalog := &workflows.ScenarioWorkflowCatalog{Scenario: "sample", ScenarioDir: root, Registry: workflows.RegistrySnapshot{Exists: true, Entries: []workflows.RegistryEntry{{File: "bas/cases/restore.json", Order: "02.01", Fixtures: []string{"restore-display-mode"}, Reset: "full"}}}, Cases: []workflows.WorkflowCase{{WorkflowAsset: workflows.WorkflowAsset{ID: "sample:bas/cases/restore.json", Scenario: "sample", Path: "bas/cases/restore.json", Type: workflows.AssetTypeCase, Role: workflows.AssetRoleValidationCase, Name: "Restore display mode", Reset: "full", ExecutionMode: "observer", Labels: map[string]string{}}}}}
	response := SearchTestSetup(catalog, "restore display mode fixture", 5)
	if len(response.Results) != 1 {
		t.Fatalf("expected setup case result, got %+v", response)
	}
	result := response.Results[0]
	if result.ID != "sample:bas/cases/restore.json" || result.Phase != "UNKNOWN" || result.TestHealth != "UNKNOWN" || result.RuntimeObserved != "NOT_OBSERVED" || result.MockFakeStatus != "UNKNOWN" || !strings.Contains(result.Summary, "fixture inventory OBSERVED") {
		t.Fatalf("setup evidence overclaimed: %+v", result)
	}
	if len(result.FixtureRefs) != 1 || result.FixtureRefs[0] != "restore-display-mode" {
		t.Fatalf("registry fixture reference missing: %+v", result)
	}
	foundAction := false
	for _, evidence := range result.Evidence {
		if evidence.Path == "bas/actions/restore-display-mode.json" && evidence.SHA256 != "" && evidence.Basis == "source_file_sha256" {
			foundAction = true
		}
	}
	if !foundAction {
		t.Fatalf("fixture source provenance missing: %+v", result.Evidence)
	}
	foundFixtureInventory := false
	for _, evidence := range response.Inventory {
		if evidence.Path == "bas/fixtures/display.json" {
			foundFixtureInventory = true
		}
	}
	if !foundFixtureInventory {
		t.Fatalf("scenario fixture inventory missing: %+v", response.Inventory)
	}
}

func TestSearchTestSetupNegativeQueryAbstains(t *testing.T) {
	catalog := &workflows.ScenarioWorkflowCatalog{Scenario: "sample", ScenarioDir: t.TempDir(), Cases: []workflows.WorkflowCase{{WorkflowAsset: workflows.WorkflowAsset{ID: "sample:bas/cases/a.json", Scenario: "sample", Path: "bas/cases/a.json", Name: "Create project", Labels: map[string]string{}}}}}
	response := SearchTestSetup(catalog, "underwater penguin invoice telescope", 5)
	if len(response.Results) != 0 || len(response.Degradations) == 0 || response.Degradations[len(response.Degradations)-1].Code != "no_setup_match" {
		t.Fatalf("negative setup query should abstain: %+v", response)
	}
}

func TestSearchTestSetupMarksSymlinkedInventoryAsPartial(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "bas", "fixtures"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "secret-fixture.json")
	if err := os.WriteFile(target, []byte(`{"fixture":"must not be read"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "bas", "fixtures", "linked.json")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	_, statuses, degradations := scanSetupInventory(&workflows.ScenarioWorkflowCatalog{Scenario: "sample", ScenarioDir: root})
	for _, status := range statuses {
		if status.Category == "fixture" {
			if status.Status != "PARTIAL_SYMLINKS_SKIPPED" || status.Count != 0 {
				t.Fatalf("symlink should be excluded and status marked partial: %+v", status)
			}
			goto statusChecked
		}
	}
	t.Fatal("fixture category status missing")

statusChecked:
	for _, degradation := range degradations {
		if degradation.Code == "setup_symlinks_skipped" {
			return
		}
	}
	t.Fatalf("symlink exclusion must be explicit: %+v", degradations)
}
