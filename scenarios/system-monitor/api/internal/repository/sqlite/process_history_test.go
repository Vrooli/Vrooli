package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

func TestProcessCountEvidenceSurvivesSQLiteReopenAndTimelineRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process.db")
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	snapshotAt := at.Add(7 * time.Second)
	repo, err := NewRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	err = repo.SaveMetricCycle(context.Background(), "process-cycle", at, []repository.MetricObservation{{
		CollectorName: "process",
		Values: map[string]interface{}{
			"status": "measured", "source": "native process table", "process_snapshot_observed_at": snapshotAt.Format(time.RFC3339Nano),
			"process_health": map[string]interface{}{
				"total_count":  37,
				"zombie_count": 0, "zombie_count_status": "unsupported", "zombie_count_reason": "host API does not expose zombie state",
			},
			"high_thread_count_total": 2,
		},
	}})
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	rows, err := reopened.GetMetrics(context.Background(), repository.MetricsFilter{CollectorName: "process"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("process history rows=%d error=%v", len(rows), err)
	}
	row := rows[0]
	if state := row.ProcessTotalCount; state.Status != "measured" || state.Value != 37 || state.Units != "processes" || state.Provenance != "native process table" || state.CycleID != "process-cycle" || !state.ObservedAt.Equal(snapshotAt) {
		t.Errorf("measured process count evidence lost: %+v", state)
	}
	if state := row.ProcessZombieCount; state.Status != "unsupported" || state.Value != 0 || state.Reason != "host API does not expose zombie state" || state.Units != "processes" {
		t.Errorf("unsupported zero promoted after reopen: %+v", state)
	}
	if state := row.ProcessHighThreadCount; state.Status != "measured" || state.Value != 2 || state.Units != "processes" {
		t.Errorf("high-thread count evidence lost: %+v", state)
	}
	if state := row.ProcessLeakCandidateCount; state.Status != "unsupported" || state.Units != "processes" {
		t.Errorf("unsupported leak detection changed after reopen: %+v", state)
	}
}
