package nodebootstrap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanMatchesCanonicalStepsAndPredictsMinimalSkips(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	fake := &fakeExec{}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	plan, err := PlanOptions([]string{
		"--control-plane-url", "http://cp:18767",
		"--setup-profile", "minimal",
		"--state-dir", stateDir,
		"--no-provision-helper",
	}, rt)
	if err != nil {
		t.Fatalf("PlanOptions: %v", err)
	}
	if plan.Version != NodePlanVersion || plan.Platform.Target != "linux/amd64" || !plan.Platform.Supported {
		t.Fatalf("plan header = %+v", plan)
	}
	if plan.Profile == nil || plan.Profile.Name != "minimal" || !strings.Contains(strings.Join(plan.Profile.Aliases, ","), "presence") {
		t.Fatalf("profile = %+v", plan.Profile)
	}
	if !plan.Posture.SkipGeneratedPackages || !plan.Posture.SkipScenarioCLIs || !plan.Posture.SkipResourceArtifacts ||
		plan.Posture.Resources != "none" || plan.Posture.Scenarios != "none" || plan.Posture.Onboarding != "none" ||
		strings.Join(plan.Posture.BootstrapTools, ",") != "git" {
		t.Fatalf("posture = %+v", plan.Posture)
	}
	if plan.Pairing.Mode != pairingModeRequestApproval || plan.Pairing.CodeFromEnv {
		t.Fatalf("pairing = %+v", plan.Pairing)
	}
	if plan.Service.Manager != "systemd" || plan.Service.Name != "vrooli-bridge-agent" || !plan.Service.AutoStart {
		t.Fatalf("service = %+v", plan.Service)
	}

	engine := New(Options{}, rt)
	engine.prepare()
	steps := engine.bootstrapSteps()
	if len(plan.Steps) != len(steps) {
		t.Fatalf("plan steps = %d, canonical steps = %d", len(plan.Steps), len(steps))
	}
	actions := map[string]PlanStep{}
	for i, step := range plan.Steps {
		if step.ID != steps[i].ID || step.Phase != steps[i].Phase {
			t.Fatalf("plan step %d = %+v, canonical = %s/%s", i, step, steps[i].Phase, steps[i].ID)
		}
		actions[step.ID] = step
	}
	for id, wantSkip := range map[string]bool{
		"prebuilt-artifacts":  true,
		"proto-refresh":       true,
		"native-vrooli":       true,
		"native-companion":    true,
		"setup-finalize":      true,
		"provisioner-install": true,
		"project-binaries":    true,
		"restart-stale":       true,
	} {
		step := actions[id]
		if (step.Action == "skip") != wantSkip {
			t.Fatalf("step %s action = %q reason=%q, want skip=%t", id, step.Action, step.SkipReason, wantSkip)
		}
		if wantSkip && step.SkipReason == "" {
			t.Fatalf("step %s skipped without reason", id)
		}
	}
	if actions["detect-os"].Action != "run" || actions["clone"].Action != "run" || actions["verify-online"].Action != "run" {
		t.Fatalf("unexpected required step actions: %+v", actions)
	}
	warnings := strings.Join(plan.Warnings, "\n")
	if !strings.Contains(warnings, "minimal profile does not install Go") {
		t.Fatalf("warnings = %v", plan.Warnings)
	}
	if len(plan.Prerequisites) == 0 || len(plan.Artifacts) == 0 {
		t.Fatalf("prerequisites=%v artifacts=%v", plan.Prerequisites, plan.Artifacts)
	}
}

func TestPlanDoesNotRunCommandsOrMutateState(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	fake := &fakeExec{}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	if _, err := PlanOptions([]string{
		"--control-plane-url", "http://cp:18767",
		"--setup-profile", "minimal",
		"--state-dir", stateDir,
	}, rt); err != nil {
		t.Fatalf("PlanOptions: %v", err)
	}
	if calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("plan executed commands: %+v", calls)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("plan created state directory: %v", err)
	}

	existing := t.TempDir()
	if _, err := PlanOptions([]string{
		"--control-plane-url", "http://cp:18767",
		"--state-dir", existing,
	}, rt); err != nil {
		t.Fatalf("PlanOptions existing state: %v", err)
	}
	entries, err := os.ReadDir(existing)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("plan wrote state files: %v", entries)
	}
}

func TestPlanPairingModesNeverExposeCode(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	fake := &fakeExec{}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	args := []string{"--control-plane-url", "http://cp:18767", "--state-dir", stateDir, "--setup-profile", "minimal"}

	paired, err := PlanOptions(args, rt)
	if err != nil {
		t.Fatal(err)
	}
	if paired.Pairing.Mode != pairingModeRequestApproval {
		t.Fatalf("unpaired mode = %q", paired.Pairing.Mode)
	}

	writeText(t, filepath.Join(stateDir, "node_id"), "node-1\n")
	writeText(t, filepath.Join(stateDir, "control_plane.pub"), "pin\n")
	paired, err = PlanOptions(args, rt)
	if err != nil {
		t.Fatal(err)
	}
	if paired.Pairing.Mode != pairingModeAlreadyPaired || paired.Pairing.NodeID != "node-1" || !paired.Pairing.PinPresent {
		t.Fatalf("paired plan = %+v", paired.Pairing)
	}
	for _, step := range paired.Steps {
		if step.ID == "pair-redeem" && step.Action != "skip" {
			t.Fatalf("already-paired pair-redeem not skipped: %+v", step)
		}
	}

	const code = "SECRET-PAIRING-CODE-123"
	rt.Environ = append(rt.Environ, "BRIDGE_PAIRING_CODE="+code)
	redeem, err := PlanOptions(args, rt)
	if err != nil {
		t.Fatal(err)
	}
	if redeem.Pairing.Mode != pairingModeAlreadyPaired || !redeem.Pairing.CodeFromEnv {
		t.Fatalf("paired + code plan = %+v", redeem.Pairing)
	}
	encoded, _ := json.Marshal(redeem)
	if strings.Contains(string(encoded), code) {
		t.Fatalf("plan JSON leaked pairing code: %s", encoded)
	}
}

func TestPlanExplicitSelectorsOverrideProfileFields(t *testing.T) {
	home := t.TempDir()
	rt, _, _, _ := newTestRuntime(t, home, &fakeExec{}, "linux", "amd64", 0)
	plan, err := PlanOptions([]string{
		"--control-plane-url", "http://cp:18767",
		"--setup-profile", "minimal",
		"--setup-environment", "development",
		"--setup-resources", "all",
		"--setup-scenarios", "all",
	}, rt)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Profile == nil || plan.Profile.Name != "minimal" {
		t.Fatalf("profile = %+v", plan.Profile)
	}
	if plan.Posture.Environment != "development" || plan.Posture.Resources != "all" || plan.Posture.Scenarios != "all" {
		t.Fatalf("posture overrides = %+v", plan.Posture)
	}
	if !plan.Posture.SkipGeneratedPackages || !plan.Posture.SkipScenarioCLIs {
		t.Fatalf("profile phase policy was not preserved: %+v", plan.Posture)
	}
}

func TestPlanReportsUnsupportedPlatformWarning(t *testing.T) {
	home := t.TempDir()
	rt, _, _, _ := newTestRuntime(t, home, &fakeExec{}, "freebsd", "amd64", 0)
	plan, err := PlanOptions([]string{"--control-plane-url", "http://cp:18767"}, rt)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Platform.Supported {
		t.Fatalf("freebsd reported supported: %+v", plan.Platform)
	}
	if !strings.Contains(strings.Join(plan.Warnings, "\n"), "exit code 3") {
		t.Fatalf("warnings = %v", plan.Warnings)
	}
	if rendered := RenderNodePlan(plan); !strings.Contains(rendered, "freebsd/amd64 (unsupported)") || !strings.Contains(rendered, "Steps:") {
		t.Fatalf("rendered plan = %s", rendered)
	}
}
