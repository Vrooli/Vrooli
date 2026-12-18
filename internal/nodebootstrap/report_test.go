package nodebootstrap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	nodestate "github.com/vrooli/platform-go/nodestate"
)

func TestBootstrapReportRecordsStepOutcomesAndFailureWithoutCreatingState(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	fake := &fakeExec{}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	engine := New(Options{
		ControlPlaneURL: "http://cp:18767",
		NodeName:        "fleet-box",
		SetupProfile:    "minimal",
		StateDir:        stateDir,
	}, rt)
	engine.beginReport()
	engine.rt.Now = func() time.Time { return time.Unix(1_700_000_000, 0) }
	engine.recordStepReport("control-plane", BootstrapStepOK, "reachable", 5)
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("report created state directory before preflight: %v", err)
	}

	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	engine.recordStepReport("clone", BootstrapStepOK, "at rev 123", 7)
	err := engine.step(context.Background(), "setup", "vrooli setup", func(context.Context) (stepResult, error) {
		return stepResult{}, failf(1, "setup exploded")
	})
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Fatalf("step error = %v, want ExitError 1", err)
	}
	engine.finishReport(BootstrapOutcomeFailed)

	report, ok, readErr := ReadBootstrapReport(stateDir)
	if readErr != nil || !ok {
		t.Fatalf("ReadBootstrapReport(ok=%v, err=%v)", ok, readErr)
	}
	if report.Version != BootstrapReportVersion || report.Outcome != BootstrapOutcomeFailed ||
		report.FailureStep != "setup" || report.FailureDetail != "setup exploded" || report.ExitCode != 1 ||
		report.NodeName != "fleet-box" || report.SetupProfile != "minimal" || report.ControlPlaneURL != "http://cp:18767" {
		t.Fatalf("report = %+v", report)
	}
	if len(report.Steps) != 3 || report.Steps[0].ID != "control-plane" || report.Steps[1].ID != "clone" || report.Steps[2].ID != "setup" ||
		report.Steps[2].Status != BootstrapStepFail || report.Steps[2].Detail != "setup exploded" {
		t.Fatalf("steps = %+v", report.Steps)
	}
	if strings.Contains(readFileString(BootstrapReportPath(stateDir)), "BRIDGE_PAIRING_CODE") {
		t.Fatalf("report contains secret material")
	}
}

func TestBootstrapReportRejectsCorruptOrUnsupportedVersion(t *testing.T) {
	stateDir := t.TempDir()
	writeText(t, BootstrapReportPath(stateDir), "{not-json")
	if _, _, err := ReadBootstrapReport(stateDir); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("corrupt report error = %v", err)
	}
	writeText(t, BootstrapReportPath(stateDir), `{"version":99,"outcome":"success"}`)
	if _, _, err := ReadBootstrapReport(stateDir); err == nil || !strings.Contains(err.Error(), "unsupported bootstrap report version") {
		t.Fatalf("unsupported version error = %v", err)
	}
}

func TestNodeStatusSurfacesLastBootstrapFailure(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	now := time.Unix(1_700_000_100, 0)
	writeNodeIdentity(t, stateDir, 1_700_000_000, "dial-out stream open")
	writeJoinConfig(t, stateDir, JoinConfig{ControlPlaneURL: "http://cp:18767", SetupProfile: "minimal"})
	writeText(t, filepath.Join(nodestate.BootstrapDir(stateDir), "setup-abc.done"), "")
	writeText(t, BootstrapReportPath(stateDir), `{
  "version": 1,
  "started_at": "2023-11-14T22:13:00Z",
  "finished_at": "2023-11-14T22:13:20Z",
  "outcome": "failed",
  "exit_code": 1,
  "failure_step": "service-install",
  "failure_detail": "Windows service install failed (exit 1)",
  "control_plane_url": "http://cp:18767",
  "steps": [{"id":"control-plane","status":"ok"}]
}`)
	status, err := InspectNodeStatus(stateDir, now, NodeInspectOptions{Home: home, GOOS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	if status.Healthy {
		t.Fatalf("node with failed last join reported healthy: %+v", status)
	}
	if status.LastJoinOutcome != BootstrapOutcomeFailed || status.LastJoinStep != "service-install" ||
		!strings.Contains(status.LastJoinDetail, "service-install: Windows service install failed") {
		t.Fatalf("last join fields = %+v", status)
	}
	found := false
	for _, check := range status.Checks {
		if check.ID == "last-join" {
			found = true
			if check.Status != NodeCheckFail || !strings.Contains(check.Detail, "service-install") ||
				!strings.Contains(check.Remediation, "vrooli node join --control-plane-url http://cp:18767") {
				t.Fatalf("last-join check = %+v", check)
			}
		}
	}
	if !found {
		t.Fatalf("last-join check missing: %+v", status.Checks)
	}
}
