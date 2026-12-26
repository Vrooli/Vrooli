package capacityhandlers

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
)

func TestMaintenanceCLIUpdatesTheWorkersWindow(t *testing.T) {
	now := time.Date(2027, 1, 1, 15, 0, 0, 0, time.UTC)
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	t.Setenv(schedule.MaintenanceFileEnv, "")
	file := filepath.Join(root, "state", "vrooli", "host", "compute-maintenance.json")
	var stdout bytes.Buffer
	handler := RootHandler(rootcli.HandlerDeps[string]{
		Stdout:       func(string) io.Writer { return &stdout },
		OutputFormat: func(string) (cliout.Format, error) { return cliout.FormatJSON, nil },
		ServiceFor:   func(string) capacityapp.Service { return capacityapp.Service{Clock: func() time.Time { return now }} },
	})
	run := func(args ...string) capacityapp.MaintenanceOutput {
		t.Helper()
		stdout.Reset()
		if err := handler("test", append([]string{"maintenance"}, args...)); err != nil {
			t.Fatal(err)
		}
		var out capacityapp.MaintenanceOutput
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := run("status"); got.Path != file || got.Window != nil {
		t.Fatalf("initial maintenance status: %+v", got)
	}
	got := run("set", "--start", "2027-01-01T09:00:00-05:00", "--end", "2027-01-01T11:00:00-05:00")
	if got.Window == nil || !got.Window.Active {
		t.Fatalf("set returned %+v", got)
	}
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := handler("test", []string{"maintenance", "set", "--start", "2027-01-01T18:00:00Z", "--end", "2027-01-01T16:00:00Z"}); err == nil {
		t.Fatal("invalid interval was accepted")
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("invalid update changed the worker file: %v", err)
	}
	if reason := schedule.MaintenanceReason(file, now); reason == "" {
		t.Fatal("worker could admit work during the published window")
	}
	if reason := schedule.MaintenanceReasonFor(file, now, true); reason == "" {
		t.Fatal("full maintenance window allowed interactive work")
	}
	got = run("set", "--start", "2027-01-01T09:00:00-05:00", "--end", "2027-01-01T11:00:00-05:00", "--allow-interactive",
		"--unload-idle", "ollama=embedding:latest", "--unload-idle", "ollama=chat:latest")
	if got.Window == nil || !got.Window.AllowInteractive ||
		schedule.MaintenanceReasonFor(file, now, true) != "" || schedule.MaintenanceReason(file, now) == "" {
		t.Fatalf("interactive maintenance scope was not retained: %+v", got)
	}
	if len(got.Window.IdleModels) != 2 || got.Window.IdleModels[0] != (schedule.IdleModel{Resource: "ollama", Model: "embedding:latest"}) {
		t.Fatalf("idle models did not survive the published window: %+v", got.Window.IdleModels)
	}
	if got := run("clear"); got.Window != nil || schedule.MaintenanceReason(file, now) != "" {
		t.Fatalf("clear returned %+v", got)
	}
	if got := run("clear"); got.Window != nil {
		t.Fatalf("retried clear returned %+v", got)
	}
}
