package engine

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/observations"
)

// [REQ:ONB-COMPLETE-REQUIRES-READY]
// Every apply item succeeding says the host changes were made. It says nothing
// about whether a required credential is present, and the marker is the flow's
// claim that it is.
func TestApplyWithheldMarkerWhenARequiredCredentialIsUnresolved(t *testing.T) {
	root := applyFixtureRoot(t, `{"logical_id": "vrooli/blocked-fixture", "field": "token", "label": "Blocked fixture token", "required": true}`)
	terminal := runApplyToTerminal(t)
	if terminal.Status != "configuration_incomplete" {
		t.Fatalf("status = %q, want configuration_incomplete: %+v", terminal.Status, terminal)
	}
	named := false
	for _, blocker := range terminal.Blockers {
		if blocker.Kind == "credential" && blocker.Name == "vrooli/blocked-fixture:token" {
			named = true
		}
	}
	if !named {
		t.Fatalf("blockers did not name the unresolved required credential: %v", terminal.Blockers)
	}
	if testutil.IsSetUp(t, root) {
		t.Fatal("the configuration-complete marker was written while a required credential was unresolved")
	}
}

// [REQ:ONB-READY-RESOURCE-PROBE]
// A successful request to enable a service cannot prove it answers.
func TestApplyWithholdsMarkerWhenRequiredResourceDoesNotAnswer(t *testing.T) {
	root := testutil.Root(t)
	t.Setenv("BUNDLE_ROOT", "")
	record := observations.New(t)
	record("records", false)
	answerProbes(t)
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","apps":{"writer":{"mode":"always_on"}}}`)
	testutil.AppFile(t, root, "writer", `"resources":{"records":{"required":true}}`)
	testutil.Write(t, filepath.Join(root, "resources", "records", "resource.json"), `{"name":"records"}`)
	testutil.Installed(t, root)
	run := runApplyToTerminal(t)
	if run.Status != "configuration_incomplete" || testutil.IsSetUp(t, root) {
		t.Fatalf("unreachable resource allowed setup to finish: %+v", run)
	}
	if len(run.Blockers) != 1 || run.Blockers[0].Kind != "resource" || run.Blockers[0].Name != "records" || run.Blockers[0].Remediation == "" {
		t.Fatalf("expected one named resource and a remedy, got %+v", run.Blockers)
	}
}

// Something optional that is missing is told, and stops nothing.
func TestSomethingOptionalMissingDoesNotStopSetup(t *testing.T) {
	root := applyFixtureRoot(t, `{"logical_id": "vrooli/optional-fixture", "field": "token", "label": "Optional fixture token", "required": false}`)
	run := runApplyToTerminal(t)
	if run.Status != applyRunApplied || len(run.Degraded) != 1 {
		t.Fatalf("run = %+v, want done, with the optional key named", run)
	}
	if !testutil.IsSetUp(t, root) {
		t.Fatal("this computer is not marked as set up")
	}
}

// applyFixtureRoot builds a repository whose apply run has one resource and one
// scenario, plus a project manifest that declares the credential under test.
func applyFixtureRoot(t *testing.T, projectCredentials string) string {
	t.Helper()
	root := t.TempDir()
	// The configuration marker lives under the runtime home, so the fixture owns
	// its own home rather than writing into the operator's.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","updated_at":"2026-08-25T00:00:00Z","apps":{"alpha":{"mode":"always_on"}}}`)
	testutil.Write(t, filepath.Join(root, ".vrooli", "service.json"), `{
  "service": {"name": "vrooli", "description": "Project scope"},
  "credentials": {"descriptors": [`+projectCredentials+`]}
}`)
	testutil.Write(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), `{"service":{"name":"alpha","system_required":true}}`)
	if err := os.MkdirAll(filepath.Join(root, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The configuration marker is the second half of first run and refuses to be
	// written before the bootstrap marker, so the fixture has to represent a
	// host on which setup already finished its bootstrap.
	testutil.Installed(t, root)
	answerProbes(t)
	return root
}

func runApplyToTerminal(t *testing.T) applyRun {
	t.Helper()
	fake := &fakecomputer.Recorder{}
	previous := ExecutorHere
	ExecutorHere = fake
	t.Cleanup(func() { ExecutorHere = previous })
	useInProcessApplyRunner(t)
	_, accepted := startApplyRequest(t, serve())
	if accepted.ID == "" {
		t.Fatal("apply response did not include a run id")
	}
	return waitApplyTerminal(t, accepted.ID)
}

func TestAssessCompletionReportsUnsuccessfulApplyItems(t *testing.T) {
	run := applyRun{Items: []applyItemResult{
		{applyItem: applyItem{Kind: "tool", Name: "docker"}, Outcome: "applied"},
		{applyItem: applyItem{Kind: "safeguard", Name: "kernel_config"}, Outcome: "needs_elevation", Remediation: "run `vrooli setup --sudo-mode=ask`"},
		{applyItem: applyItem{Kind: "scenario", Name: "alpha"}, Outcome: "already_satisfied"},
	}}
	left := undone(run)
	if len(left) != 1 || left[0].Kind != "apply" || left[0].Name != "safeguard:kernel_config" {
		t.Fatalf("undone = %+v", left)
	}
}

func TestAssessCompletionAcceptsNotApplicableApplyItems(t *testing.T) {
	run := applyRun{Items: []applyItemResult{{applyItem: applyItem{Kind: "safeguard", Name: "linux-only", State: "not_applicable"}, Outcome: "not_applicable"}}}
	if left := undone(run); len(left) != 0 {
		t.Fatalf("not-applicable item blocked completion: %#v", left)
	}
	if got := applyDisposition("not_applicable"); got != "not_applicable" {
		t.Fatalf("disposition = %q, want not_applicable", got)
	}
}
