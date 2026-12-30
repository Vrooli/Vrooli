package bundleruntime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/diagnostics"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/telemetry"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/testutil"
)

type failingProcessRunner struct {
	err error
}

func (runner failingProcessRunner) Start(context.Context, string, []string, []string, string, io.Writer, io.Writer) (Process, error) {
	return nil, runner.err
}

func TestStartupFailureEvidenceClassifiesProcessStart(t *testing.T) {
	tmp := t.TempDir()
	binKey := platformBinaryKey()
	m := &manifest.Manifest{
		App: manifest.App{Name: "test-app", Version: "1.0.0"},
		Services: []manifest.Service{{
			ID:       "api",
			Binaries: map[string]manifest.Binary{binKey: {Path: "bin/api"}},
		}},
	}
	s := newTestSupervisor(t, testSupervisorConfig{manifest: m, bundlePath: tmp, appData: tmp})
	s.procRunner = failingProcessRunner{err: &os.PathError{
		Op: "start", Path: `C:\Users\Ada\Private\api.exe`, Err: fs.ErrPermission,
	}}

	s.launchOneService(context.Background(), m.Services[0])

	status := s.ServiceStatuses()["api"]
	if status.Ready || status.Failure == nil {
		t.Fatalf("status = %#v, want terminal failure evidence", status)
	}
	if status.Failure.ServiceID != "api" || status.Failure.Stage != diagnostics.StageProcessStart ||
		status.Failure.Operation != "start_process" || status.Failure.Reason != diagnostics.ReasonAccessDenied {
		t.Fatalf("failure = %#v", status.Failure)
	}
	if strings.Contains(status.Message, "Ada") || strings.Contains(status.Message, `C:\Users`) {
		t.Fatalf("status message leaked path data: %q", status.Message)
	}

	raw, err := s.fs.ReadFile(diagnostics.FailurePath(tmp))
	if err != nil {
		t.Fatalf("read durable failure evidence: %v", err)
	}
	var stored diagnostics.Failure
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("decode failure evidence: %v", err)
	}
	if stored.ServiceID != "api" || stored.Stage != diagnostics.StageProcessStart || stored.Reason != diagnostics.ReasonAccessDenied {
		t.Fatalf("stored failure = %#v", stored)
	}
	if strings.Contains(string(raw), "Ada") || strings.Contains(string(raw), tmp) {
		t.Fatalf("evidence leaked local path data: %s", raw)
	}
}

func TestStartupFailureEvidenceClassifiesProcessExit(t *testing.T) {
	clock := testutil.NewMockClock(time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC))
	s := &Supervisor{
		appData:       t.TempDir(),
		fs:            testutil.NewMockFileSystem(),
		clock:         clock,
		telemetry:     telemetry.NopRecorder{},
		serviceStatus: make(map[string]ServiceStatus),
		procs:         make(map[string]*serviceProcess),
	}
	proc := testutil.NewMockProcess(42)
	svcProc := &serviceProcess{proc: proc, service: manifest.Service{ID: "api", Type: "api-binary"}}
	s.setProc("api", svcProc)
	s.setStatus("api", ServiceStatus{Message: "starting"})

	s.monitorExit(svcProc, proc)
	proc.Exit(errors.New("process ended"))
	s.wg.Wait()

	status, _ := s.getStatus("api")
	if status.Failure == nil || status.Failure.Stage != diagnostics.StageProcessExit ||
		status.Failure.Operation != "wait_process" || status.Failure.Reason != diagnostics.ReasonExited {
		t.Fatalf("status failure = %#v", status.Failure)
	}
	if !strings.Contains(status.Message, "exited") {
		t.Fatalf("status message = %q, want exit explanation", status.Message)
	}
	if _, err := s.fs.ReadFile(diagnostics.FailurePath(s.appData)); err != nil {
		t.Fatalf("durable exit evidence missing: %v", err)
	}
}

func TestStartupFailureEvidenceClassifiesReadinessCheck(t *testing.T) {
	clock := testutil.NewMockClock(time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC))
	checker := testutil.NewMockHealthChecker()
	checker.SetWaitReadinessErr(context.DeadlineExceeded)
	s := &Supervisor{
		appData:       t.TempDir(),
		fs:            testutil.NewMockFileSystem(),
		clock:         clock,
		healthChecker: checker,
		telemetry:     telemetry.NopRecorder{},
		serviceStatus: make(map[string]ServiceStatus),
		procs:         make(map[string]*serviceProcess),
		opts:          Options{Manifest: &manifest.Manifest{}},
	}
	svc := manifest.Service{ID: "api", Readiness: manifest.ReadinessCheck{Type: "health_success"}}
	svcProc := &serviceProcess{service: svc}
	s.setProc("api", svcProc)
	s.setStatus("api", ServiceStatus{Message: "starting"})

	s.monitorReadiness(context.Background(), svc, nil)
	s.wg.Wait()

	status, _ := s.getStatus("api")
	if status.Failure == nil || status.Failure.Stage != diagnostics.StageReadinessCheck ||
		status.Failure.Operation != "readiness" || status.Failure.Reason != diagnostics.ReasonTimeout {
		t.Fatalf("status failure = %#v", status.Failure)
	}
	if status.StartupFailure != 0 {
		t.Fatalf("readiness failure changed startup_failure = %d, want 0", status.StartupFailure)
	}
	if !strings.Contains(status.Message, "timed out") {
		t.Fatalf("status message = %q, want timeout explanation", status.Message)
	}
}

func TestRuntimeFailureRecordWritesLocalLogWithoutPipes(t *testing.T) {
	s := &Supervisor{
		appData:   t.TempDir(),
		fs:        testutil.NewMockFileSystem(),
		clock:     testutil.NewMockClock(time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)),
		telemetry: telemetry.NopRecorder{},
	}
	s.recordRuntimeFailure("start_runtime", &os.PathError{
		Op: "open", Path: "/home/ada/private/bundle.json", Err: fs.ErrNotExist,
	})

	raw, err := s.fs.ReadFile(diagnostics.FailurePath(s.appData))
	if err != nil {
		t.Fatalf("read failure evidence: %v", err)
	}
	if !strings.Contains(string(raw), `"stage": "runtime_start"`) || !strings.Contains(string(raw), `"reason": "missing_path"`) {
		t.Fatalf("evidence = %s", raw)
	}
	if strings.Contains(string(raw), "Ada") || strings.Contains(string(raw), "/home/") {
		t.Fatalf("runtime evidence leaked path data: %s", raw)
	}
	logData, err := s.fs.ReadFile(diagnostics.RuntimeLogPath(s.appData))
	if err != nil || !strings.Contains(string(logData), "runtime stage=runtime_start") {
		t.Fatalf("runtime log = %q, err = %v", logData, err)
	}
}
