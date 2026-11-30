package schedule

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	clockschedule "github.com/vrooli/api-core/schedule"
)

func TestMaintenanceDrainsCurrentBatchThenResumes(t *testing.T) {
	var h *harness
	h = newHarness(t, harnessOptions{
		Policy: Policy{Mode: ModeEager},
		Executor: ExecutorFunc(func(_ context.Context, _ Job) (Result, error) {
			h.clock.Advance(time.Minute)
			return Result{}, nil
		}),
	})
	h.scheduler.maintenanceFile = filepath.Join(t.TempDir(), "maintenance.json")
	window := clockschedule.MaintenanceStatus{Start: testEpoch.Add(time.Minute), End: testEpoch.Add(3 * time.Minute)}
	body, err := json.Marshal(window)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.scheduler.maintenanceFile, body, 0600); err != nil {
		t.Fatal(err)
	}
	h.submit(t, jobSpec("embedding", "embed", "owner"), jobSpec("summary", "summarize", "owner"))
	first := h.mustTick(t)
	if first.Ran != 1 || !strings.HasPrefix(first.Gate, "maintenance: paused") {
		t.Fatalf("expected one batch to finish before pausing: %+v", first)
	}
	id := "embedding"
	if first.Executed[0] == id {
		id = "summary"
	}
	if job := h.job(t, id); job.State != StateQueued || job.Attempts != 0 {
		t.Fatalf("pause should preserve the queued job: %+v", job)
	}
	_, active, _ := h.admission.snapshot()
	if active != 0 {
		t.Fatalf("maintenance left %d capacity leases active", active)
	}
	if status := h.status(t); status.Maintenance == nil || !status.Maintenance.Active || status.Queue.Depth != 1 {
		t.Fatalf("invalid paused status: %+v", status)
	}
	h.clock.Set(window.End)
	if got := h.mustTick(t); got.Ran != 1 || got.Executed[0] != id {
		t.Fatalf("expected automatic resumption: %+v", got)
	}
}

func TestMaintenanceInvalidUpdateGatesWithoutMutatingQueue(t *testing.T) {
	h := newGrantHarness(t, Policy{Mode: ModeEager})
	path := filepath.Join(t.TempDir(), "maintenance.json")
	h.scheduler.maintenanceFile = path
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	h.submit(t, jobSpec("work", "embed", "owner"))
	if got := h.mustTick(t); got.Ran != 0 || !strings.HasPrefix(got.Gate, "maintenance: window unavailable") {
		t.Fatalf("expected invalid configuration to gate dispatch: %+v", got)
	}
	if status := h.status(t); status.Maintenance == nil || status.Maintenance.Error == "" || status.Queue.Depth != 1 {
		t.Fatalf("expected actionable status: %+v", status)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := h.mustTick(t); got.Ran != 1 {
		t.Fatalf("expected work to resume after removing the file: %+v", got)
	}
}
