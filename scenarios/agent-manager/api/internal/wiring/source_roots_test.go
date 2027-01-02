package wiring

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"agent-manager/internal/runreport"

	"agent-manager/internal/permissionpolicy"
	"agent-manager/internal/rolepolicy"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestRetainedReceiptAndSupervisionUseCanonicalSource(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "agent-manager")
	source := filepath.Join(fixture.Root, "scenarios", "agent-manager")
	retained := t.TempDir()
	for _, key := range []string{"PROJECT_ROOT", "VROOLI_SOURCE_ROOT", "VROOLI_ROOT", "AGENT_MANAGER_EFFORT_ROOT", "AGENT_MANAGER_ROLE_POLICY_CATALOG_PATH", "AGENT_MANAGER_PERMISSION_POLICY_CATALOG_PATH"} {
		t.Setenv(key, "")
	}
	t.Setenv("SCENARIO_NAME", "agent-manager")
	t.Setenv("VROOLI_SCENARIO", "agent-manager")
	t.Setenv("SCENARIO_PATH", source)
	t.Setenv("VROOLI_SCENARIO_DIR", source)
	runtime := t.TempDir()
	t.Setenv("AGENT_MANAGER_RUNTIME_ROOT", runtime)
	declaration := filepath.Join(source, ".vrooli", "vrooli-events", "receipt-capture.json")
	repocontracttest.WriteFile(t, declaration, `{"policies":[{"targetScenario":"canonical-target"}]}`)
	t.Chdir(retained)
	path, err := receiptCaptureDeclarationPath()
	if err != nil || path != declaration {
		t.Fatalf("receipt path=%q err=%v", path, err)
	}
	targets, err := receiptCaptureTargets()
	if err != nil || len(targets) != 1 || targets[0] != "canonical-target" {
		t.Fatalf("targets=%v err=%v", targets, err)
	}
	effort, err := effortDiscoveryConfig()
	if err != nil || effort.ProjectRoot != fixture.Root {
		t.Fatalf("effort=%+v err=%v", effort, err)
	}
	contract, err := repocontract.LoadDefault(fixture.Root)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := contract.RuntimeHomeEntry(string(filepath.Separator), repocontract.HomeKeyPlanArtifacts)
	if err != nil {
		t.Fatal(err)
	}
	if effort.Root != filepath.Join(runtime, entry.RelPath, "efforts") {
		t.Fatalf("effort state moved to source: %q", effort.Root)
	}
	if got := rolepolicy.ResolvePath(); got != filepath.Join(source, "config", "role-policy-catalog.json") {
		t.Fatalf("role catalog=%q", got)
	}
	if got := permissionpolicy.ResolvePath(); got != filepath.Join(source, "config", "permission-policy-catalog.json") {
		t.Fatalf("permission catalog=%q", got)
	}
	explicitEfforts := t.TempDir()
	t.Setenv("AGENT_MANAGER_EFFORT_ROOT", explicitEfforts)
	effort, err = effortDiscoveryConfig()
	if err != nil || effort.Root != explicitEfforts || effort.ProjectRoot != fixture.Root {
		t.Fatalf("explicit effort=%+v err=%v", effort, err)
	}
	t.Setenv("PROJECT_ROOT", filepath.Join(fixture.Root, "missing"))
	if _, err = receiptCaptureDeclarationPath(); err == nil {
		t.Fatal("receipt accepted invalid root")
	}
	if _, err = effortDiscoveryConfig(); err == nil {
		t.Fatal("supervision accepted invalid root")
	}
	if rolepolicy.ResolvePath() != "" || permissionpolicy.ResolvePath() != "" {
		t.Fatal("invalid root fell through to relative catalog")
	}
	if cwd, _ := os.Getwd(); cwd != retained {
		t.Fatal("lookup changed runtime working directory")
	}
}

func TestInvalidDeclarationSourceIsUnavailableNotPolicyAbsent(t *testing.T) {
	summary, decisive := receiptCaptureAvailability(context.Background(), nil, nil, fmt.Errorf("invalid root"))
	if !decisive || summary.State != runreport.AvailabilityUnavailable {
		t.Fatalf("summary=%+v decisive=%v", summary, decisive)
	}
	for _, freshness := range catalogFreshnessReader("")(context.Background()) {
		if freshness.Status != "invalid" || freshness.PolicyPath != "" {
			t.Fatalf("invalid root read relative catalog: %+v", freshness)
		}
	}
}

func TestGrokSessionsRootUsesConfiguredHome(t *testing.T) {
	if got := grokSessionsRoot(""); got != "" {
		t.Fatalf("empty GROK_HOME root = %q", got)
	}
	home := filepath.Join(t.TempDir(), "grok-home")
	if got, want := grokSessionsRoot(home), filepath.Join(home, "sessions"); got != want {
		t.Fatalf("configured Grok session root = %q, want %q", got, want)
	}
}

func TestCursorStateRootPrefersLinuxConfigAndSupportsLegacyRoot(t *testing.T) {
	home := t.TempDir()
	configRoot := filepath.Join(home, ".config", "Cursor", "User", "workspaceStorage")
	legacyRoot := filepath.Join(home, ".cursor", "User", "workspaceStorage")
	if got, want := cursorStateRoot(home), configRoot; got != want {
		t.Fatalf("default Cursor root = %q, want %q", got, want)
	}
	if err := os.MkdirAll(legacyRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := cursorStateRoot(home); got != legacyRoot {
		t.Fatalf("legacy Cursor root = %q, want %q", got, legacyRoot)
	}
	if err := os.MkdirAll(configRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := cursorStateRoot(home); got != configRoot {
		t.Fatalf("preferred Cursor root = %q, want %q", got, configRoot)
	}
}

// A new package must pass its health check before it becomes current. The
// release on trial owns the policies, even when Vrooli also bundles the app.
func TestPackagedPolicyCatalogsFollowTheReleaseBeingTried(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "agent-manager")
	for _, key := range []string{"PROJECT_ROOT", "VROOLI_SOURCE_ROOT", "AGENT_MANAGER_ROLE_POLICY_CATALOG_PATH", "AGENT_MANAGER_PERMISSION_POLICY_CATALOG_PATH"} {
		t.Setenv(key, "")
	}
	t.Setenv("VROOLI_ROOT", fixture.Root)
	t.Setenv("SCENARIO_NAME", "agent-manager")
	t.Setenv("VROOLI_SCENARIO", "agent-manager")
	packaged := t.TempDir()
	t.Setenv("SCENARIO_PATH", packaged)
	t.Setenv("VROOLI_SCENARIO_DIR", packaged)
	marker := filepath.Join(packaged, repocontract.AppPackageMarker)
	repocontracttest.WriteFile(t, marker, `{"schema_version":1,"id":"agent-manager"}`)
	for _, name := range []string{"role-policy-catalog.json", "permission-policy-catalog.json"} {
		source := filepath.Join(repocontracttest.ProjectRoot(t), "scenarios", "agent-manager", "config", name)
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		repocontracttest.WriteFile(t, filepath.Join(packaged, "config", name), string(data))
	}
	if _, err := rolepolicy.Load(rolepolicy.ResolvePath()); err != nil {
		t.Errorf("package role policies: %v", err)
	}
	if _, err := permissionpolicy.Load(permissionpolicy.ResolvePath()); err != nil {
		t.Errorf("package permission policies: %v", err)
	}
	t.Setenv("SCENARIO_PATH", t.TempDir())
	if rolepolicy.ResolvePath() != "" {
		t.Error("accepted conflicting scenario folders")
	}
	t.Setenv("SCENARIO_PATH", packaged)
	repocontracttest.WriteFile(t, marker, `{"schema_version":1,"id":"another-app"}`)
	if permissionpolicy.ResolvePath() != "" {
		t.Error("accepted a different app's policies")
	}
}
