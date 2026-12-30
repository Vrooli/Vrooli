package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
)

func TestClassifyActionableFailureReasons(t *testing.T) {
	code := 2
	personal := &os.PathError{Op: "open", Path: `C:\Users\Ada\Private\api.exe`, Err: fs.ErrPermission}
	tests := []struct {
		name   string
		stage  Stage
		err    error
		code   *int
		reason Reason
	}{
		{"missing path", StagePrepare, &os.PathError{Op: "open", Path: `/home/ada/private/config`, Err: fs.ErrNotExist}, nil, ReasonMissingPath},
		{"access denied", StageProcessStart, personal, nil, ReasonAccessDenied},
		{"storage full", StagePrepare, errors.New("write failed: no space left on device"), nil, ReasonStorageFull},
		{"port in use", StagePrepare, errors.New("listen: address already in use"), nil, ReasonPortInUse},
		{"readiness timeout", StageReadinessCheck, context.DeadlineExceeded, nil, ReasonTimeout},
		{"process start fallback", StageProcessStart, errors.New("start failed"), nil, ReasonStartFailed},
		{"process exit", StageProcessExit, errors.New("exit status 2"), &code, ReasonExited},
		{"readiness fallback", StageReadinessCheck, errors.New("not healthy"), nil, ReasonUnhealthy},
		{"dependency", StageDependency, errors.New("still waiting"), nil, ReasonDependencyBlocked},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			failure := Classify("api", tc.stage, "operation", tc.err, tc.code)
			if failure.Reason != tc.reason {
				t.Fatalf("reason = %q, want %q", failure.Reason, tc.reason)
			}
			for _, text := range []string{failure.Description(), failure.Summary()} {
				if strings.Contains(text, "Ada") || strings.Contains(text, "Private") || strings.Contains(text, "C:\\") {
					t.Fatalf("failure text leaked path data: %q", text)
				}
			}
		})
	}
}

func TestRecordWritesDurablePathFreeEvidenceAndLog(t *testing.T) {
	appData := t.TempDir()
	files := infra.RealFileSystem{}
	at := time.Date(2026, 12, 30, 10, 2, 3, 0, time.UTC)
	code := 1
	failure := Failure{
		ServiceID:  "api",
		Stage:      StageProcessExit,
		Operation:  "wait_process",
		Reason:     ReasonExited,
		ExitCode:   &code,
		ObservedAt: at,
	}

	if err := Record(files, appData, failure); err != nil {
		t.Fatalf("Record() error = %v", err)
	}
	if err := AppendRuntimeLog(files, appData, failure); err != nil {
		t.Fatalf("second AppendRuntimeLog() error = %v", err)
	}

	raw, err := os.ReadFile(FailurePath(appData))
	if err != nil {
		t.Fatalf("read evidence: %v", err)
	}
	var stored struct {
		Version int `json:"version"`
		Failure
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("decode evidence: %v", err)
	}
	if stored.Version != 1 || stored.ServiceID != "api" || stored.Stage != StageProcessExit ||
		stored.Reason != ReasonExited || stored.ExitCode == nil || *stored.ExitCode != 1 {
		t.Fatalf("stored evidence = %#v, raw = %s", stored, raw)
	}
	if strings.Contains(string(raw), appData) {
		t.Fatalf("evidence contains local app data path: %s", raw)
	}

	logData, err := os.ReadFile(RuntimeLogPath(appData))
	if err != nil {
		t.Fatalf("read runtime log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(logData)), "\n")
	if len(lines) != 2 {
		t.Fatalf("runtime log lines = %d, want 2: %s", len(lines), logData)
	}
	if !strings.Contains(lines[0], "service api stage=process_exit") || !strings.Contains(lines[0], "exited with code 1") {
		t.Fatalf("runtime log line = %q", lines[0])
	}
	if strings.Contains(string(logData), appData) {
		t.Fatalf("runtime log contains local app data path: %s", logData)
	}
	if info, err := os.Stat(filepath.Join(appData, "runtime", "startup-failure.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("evidence file mode = %v, err = %v, want 0600", info, err)
	}
}
