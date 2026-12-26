package repository

import (
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestProcessHistoryProjectionPreservesZeroUnsupportedAndInvalidStates(t *testing.T) {
	at := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		values map[string]interface{}
		want   string
		value  float64
	}{
		{
			name: "measured zero",
			values: map[string]interface{}{
				"process_health":          map[string]interface{}{"total_count": 0, "zombie_count": 0, "zombie_count_status": "measured"},
				"high_thread_count_total": 0,
			},
			want: "measured",
		},
		{
			name: "unsupported zombie state",
			values: map[string]interface{}{
				"process_health":          map[string]interface{}{"total_count": 20, "zombie_count": 0, "zombie_count_status": "unsupported", "zombie_count_reason": "host API has no zombie state"},
				"high_thread_count_total": 0,
			},
			want:  "measured",
			value: 20,
		},
		{
			name: "invalid count",
			values: map[string]interface{}{
				"process_health": map[string]interface{}{"total_count": 1.5},
			},
			want: "failed",
		},
		{
			name: "measured status without value",
			values: map[string]interface{}{
				"process_health":           map[string]interface{}{"total_count": 12, "zombie_count_status": "measured"},
				"high_thread_count_status": "measured",
			},
			want:  "measured",
			value: 12,
		},
		{
			name: "malformed snapshot timestamp",
			values: map[string]interface{}{
				"process_health":               map[string]interface{}{"total_count": 12},
				"process_snapshot_observed_at": "not-a-time",
			},
			want: "failed",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := &models.MetricsResponse{}
			HydrateMetricObservation(got, "process-cycle", at, "process", test.values)
			if got.ProcessTotalCount.Status != test.want || got.ProcessTotalCount.Value != test.value {
				t.Fatalf("total process state = %+v", got.ProcessTotalCount)
			}
			wantObservedAt := at
			if test.name == "malformed snapshot timestamp" {
				wantObservedAt = time.Time{}
			}
			if got.ProcessTotalCount.Units != "processes" || got.ProcessTotalCount.Provenance == "" || got.ProcessTotalCount.CycleID != "process-cycle" || !got.ProcessTotalCount.ObservedAt.Equal(wantObservedAt) {
				t.Fatalf("process total witness incomplete: %+v", got.ProcessTotalCount)
			}
			if test.name == "unsupported zombie state" && (got.ProcessZombieCount.Status != "unsupported" || got.ProcessZombieCount.Value != 0 || got.ProcessZombieCount.Reason == "") {
				t.Fatalf("unsupported zombie state became healthy zero: %+v", got.ProcessZombieCount)
			}
			if got.ProcessLeakCandidateCount.Status != "unsupported" || got.ProcessLeakCandidateCount.Value != 0 {
				t.Fatalf("unimplemented leak detection became a value: %+v", got.ProcessLeakCandidateCount)
			}
			if test.name == "measured status without value" && (got.ProcessZombieCount.Status != "failed" || got.ProcessHighThreadCount.Status != "failed") {
				t.Fatalf("missing count with measured status survived as healthy zero: zombie=%+v high_thread=%+v", got.ProcessZombieCount, got.ProcessHighThreadCount)
			}
			if test.name == "malformed snapshot timestamp" && !got.ProcessTotalCount.ObservedAt.IsZero() {
				t.Fatalf("malformed process timestamp fell back to cycle time: %+v", got.ProcessTotalCount)
			}
		})
	}
}
