//nolint:goconst // test data deliberately reuses stable command fixtures.
package setup

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	hostreqspec "github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	setupassets "github.com/vrooli/vrooli/internal/setup/assets"
	"github.com/vrooli/vrooli/internal/setupprivilege"
)

func TestPlanScenarioAssetsSkipsScenariosWithoutAssetPlans(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scenarios", "alpha", ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	previewCalls := 0
	flow := setupFlow{
		service: &setupService{deps: setupDeps{ensureRequirements: func(vrooliruntime.EnsureOptions, hostreq.Resolution) (vrooliruntime.Report, error) {
			previewCalls++
			return vrooliruntime.Report{}, nil
		}}},
		root:   root,
		opts:   Options{Scenarios: "alpha"},
		stdout: io.Discard,
	}
	plans, err := flow.planScenarioAssets(hostreq.Resolution{}, vrooliruntime.EnsureOptions{})
	if err != nil {
		t.Fatalf("planScenarioAssets: %v", err)
	}
	if len(plans) != 0 || previewCalls != 0 {
		t.Fatalf("plans=%d preview calls=%d; scenarios without declared asset plans must not add setup work", len(plans), previewCalls)
	}
}

func TestPlanScenarioAssetsUsesSelectedScenarioManifestAndToolPreview(t *testing.T) {
	root := t.TempDir()
	plan, _, found, err := setupassets.LoadScenarioPlan(filepath.Clean(filepath.Join("..", "..")), "compute-manager")
	if err != nil || !found {
		t.Fatalf("load source fixture plan: found=%v err=%v", found, err)
	}
	planPath := filepath.Join(root, "scenarios", "compute-manager", ".vrooli", "setup-assets.json")
	if err := os.MkdirAll(filepath.Dir(planPath), 0o755); err != nil {
		t.Fatal(err)
	}
	planBytes, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, planBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	previewCalls, inspectCalls := 0, 0
	toolPackages := []hostreqkit.ToolStatus{
		{Name: "qemu", PackageName: "qemu-system-x86"},
		{Name: "qemu-arm", PackageName: "qemu-system-arm"},
		{Name: "cloud-localds", PackageName: "cloud-image-utils"},
	}
	flow := setupFlow{
		service: &setupService{deps: setupDeps{
			ensureRequirements: func(opts vrooliruntime.EnsureOptions, _ hostreq.Resolution) (vrooliruntime.Report, error) {
				previewCalls++
				if !opts.DryRun {
					t.Fatal("asset tool validation must use a read-only host-tool preview")
				}
				return vrooliruntime.Report{Host: hostreqkit.Host{OS: "linux", PackageManager: "apt"}, Tools: toolPackages}, nil
			},
			inspectSetupAssetPlan: func(_ context.Context, gotRoot string, gotPlan setupassets.Plan, gotPath string) (setupassets.Inspection, error) {
				inspectCalls++
				if gotRoot != root || gotPath != planPath || len(gotPlan.Images) != 2 {
					t.Fatalf("inspected wrong selected asset plan: root=%q path=%q images=%d", gotRoot, gotPath, len(gotPlan.Images))
				}
				return setupassets.Inspection{DestinationFreeBytes: 120_000_000_000, GrowthHeadroomBytes: 25_000_000_000}, nil
			},
		}},
		root:   root,
		opts:   Options{Context: context.Background(), Scenarios: "compute-manager"},
		stdout: io.Discard,
	}
	plans, err := flow.planScenarioAssets(hostreq.Resolution{}, vrooliruntime.EnsureOptions{})
	if err != nil {
		t.Fatalf("planScenarioAssets: %v", err)
	}
	if len(plans) != 1 || plans[0].name != "compute-manager" || previewCalls != 1 || inspectCalls != 1 {
		t.Fatalf("plans=%+v previewCalls=%d inspectCalls=%d", plans, previewCalls, inspectCalls)
	}
}

func TestApplyAssetPlansUsesTheActiveSetupPrivilegeSession(t *testing.T) {
	session := &setupAssetSessionStub{}
	called := false
	service := &setupService{deps: setupDeps{
		applySetupAssetPlan: func(_ context.Context, _, name, _ string, _ setupassets.Inspection, _, _ io.Writer, got setupprivilege.A2AssetCommitSession) error {
			called = true
			if name != "compute-manager" || got != session {
				t.Fatalf("asset apply name/session = %q/%T, want compute-manager/%T", name, got, session)
			}
			if session.closed {
				t.Fatal("setup privilege session closed before asset commit")
			}
			return nil
		},
	}}
	flow := setupFlow{service: service, opts: Options{Context: context.Background(), SudoMode: "ask"}, stdout: io.Discard, stderr: io.Discard}
	resolved := resolvedSetup{
		ensure:     vrooliruntime.EnsureOptions{SetupPrivilegeSession: session},
		assetPlans: []scenarioAssetPlan{{name: "compute-manager"}},
	}
	if err := flow.applyAssetPlans(resolved); err != nil {
		t.Fatalf("applyAssetPlans: %v", err)
	}
	if !called {
		t.Fatal("asset plan was not applied")
	}
}

type setupAssetSessionStub struct {
	closed      bool
	brokerCalls int
}

func (*setupAssetSessionStub) InstallPackage(string, string) error                  { return nil }
func (*setupAssetSessionStub) InstallAptRepository(string, []byte, string) error    { return nil }
func (*setupAssetSessionStub) InstallOnboardingApplyGrant([]string, []string) error { return nil }
func (*setupAssetSessionStub) InstallAppArmorProfile(string) error                  { return nil }
func (s *setupAssetSessionStub) InstallPrivilegeBroker(context.Context, string) (privilegebroker.SetupStatus, error) {
	s.brokerCalls++
	return privilegebroker.SetupStatus{Supported: true, Available: true}, nil
}
func (s *setupAssetSessionStub) CommitA2Assets(context.Context, string, setupprivilege.A2AssetReceipt) error {
	return nil
}
func (s *setupAssetSessionStub) Close() error { s.closed = true; return nil }

func TestScenarioSetupKeepsPrivilegeSessionThroughAssetCommit(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	plan, _, found, err := setupassets.LoadScenarioPlan(filepath.Clean(filepath.Join("..", "..")), "compute-manager")
	if err != nil || !found {
		t.Fatalf("load A2 fixture plan: found=%v err=%v", found, err)
	}
	planPath := filepath.Join(root, "scenarios", "compute-manager", ".vrooli", "setup-assets.json")
	if err := os.MkdirAll(filepath.Dir(planPath), 0o755); err != nil {
		t.Fatal(err)
	}
	planBytes, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, planBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	session := &setupAssetSessionStub{}
	svc := stubSetupDeps(t)
	svc.deps.resolveHostRequirements = func(string, string, hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{Tools: []hostreqspec.ResolvedRequirement{{Name: "qemu"}}}, nil
	}
	svc.deps.elevationFacts = func() hostreqkit.ElevationFacts {
		return hostreqkit.ElevationFacts{Platform: "linux", Elevated: false, CanElevate: true, Mechanism: "sudo"}
	}
	svc.deps.osExecutable = func() (string, error) { return "/reviewed/vrooli", nil }
	svc.deps.newSetupPrivilegeSession = func(_ context.Context, executable string, _, _ io.Writer) setupPrivilegeSession {
		if executable != "/reviewed/vrooli" {
			t.Fatalf("session executable = %q", executable)
		}
		return session
	}
	toolReport := vrooliruntime.Report{Host: hostreqkit.Host{OS: "linux", PackageManager: "apt"}, Tools: []hostreqkit.ToolStatus{
		{Name: "qemu", PackageName: "qemu-system-x86"},
		{Name: "qemu-arm", PackageName: "qemu-system-arm"},
		{Name: "cloud-localds", PackageName: "cloud-image-utils"},
	}}
	ensureCalls := 0
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, _ hostreq.Resolution) (vrooliruntime.Report, error) {
		ensureCalls++
		if ensureCalls == 1 {
			if !opts.DryRun || opts.SetupPrivilegeSession != nil {
				t.Fatal("asset package preview must remain read-only and outside the worker")
			}
			return toolReport, nil
		}
		if opts.DryRun || opts.SetupPrivilegeSession != session || session.closed {
			t.Fatal("scenario requirements must use the open setup session")
		}
		return toolReport, nil
	}
	svc.deps.inspectSetupAssetPlan = func(context.Context, string, setupassets.Plan, string) (setupassets.Inspection, error) {
		return setupassets.Inspection{DestinationFreeBytes: 120_000_000_000, GrowthHeadroomBytes: 25_000_000_000}, nil
	}
	assetCalled := false
	svc.deps.applySetupAssetPlan = func(_ context.Context, _, scenario, _ string, _ setupassets.Inspection, _, _ io.Writer, got setupprivilege.A2AssetCommitSession) error {
		assetCalled = true
		if scenario != "compute-manager" || got != session || session.closed {
			t.Fatal("scenario asset commit did not receive the active session")
		}
		return nil
	}
	if err := svc.runScenarioHostSetup(root, home, Options{Context: context.Background(), ScenarioName: "compute-manager", SudoMode: "ask"}, io.Discard, io.Discard); err != nil {
		t.Fatalf("runScenarioHostSetup: %v", err)
	}
	if ensureCalls != 2 || !assetCalled || !session.closed {
		t.Fatalf("ensure calls=%d asset called=%v session closed=%v", ensureCalls, assetCalled, session.closed)
	}
}

// AI_CHECK: GO_MIGRATION_TEST_QUALITY=4 | LAST: 2026-04-16
