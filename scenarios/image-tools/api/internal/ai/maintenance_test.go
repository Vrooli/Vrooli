package ai

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"image-tools/internal/jobs"
)

func TestLocalModelAdmissionWaitsDuringMaintenance(t *testing.T) {
	now := time.Now()
	window, err := json.Marshal(map[string]time.Time{
		"start": now.Add(-time.Hour), "end": now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "maintenance.json")
	if err := os.WriteFile(path, window, 0600); err != nil {
		t.Fatal(err)
	}
	engine := &Engine{deps: Deps{MaintenanceFile: path}}
	for _, lane := range []jobs.Lane{jobs.LaneCPU, jobs.LaneGPU} {
		admission, err := engine.Admit(t.Context(), jobs.Job{Lane: lane})
		if !errors.Is(err, jobs.ErrCapacityBusy) || admission.Release != nil {
			t.Fatalf("local admission must wait before acquiring resources: %+v, %v", admission, err)
		}
	}
	if _, err := engine.Admit(t.Context(), jobs.Job{Lane: jobs.LaneNetwork}); err == nil || errors.Is(err, jobs.ErrCapacityBusy) {
		t.Fatalf("network admission must reach payload validation: %v", err)
	}
}
