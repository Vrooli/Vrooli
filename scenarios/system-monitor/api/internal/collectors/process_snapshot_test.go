package collectors

import (
	"context"
	"testing"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/procsampler"
)

type fixedProcessSampler struct {
	samples []procsampler.ProcessSample
	calls   int
}

func (s *fixedProcessSampler) Sample(context.Context) ([]procsampler.ProcessSample, error) {
	s.calls++
	return append([]procsampler.ProcessSample(nil), s.samples...), nil
}

func TestProcessCollectorUsesOneSnapshotForCycle(t *testing.T) {
	sampler := &fixedProcessSampler{samples: []procsampler.ProcessSample{
		{PID: 22, Comm: "postgres", State: "Z", CPUPct: 1, RSSKB: 30, Threads: 24, MetricsStatus: "measured"},
		{PID: 11, Comm: "node-worker", State: "S", CPUPct: 4, RSSKB: 20, Threads: 2, MetricsStatus: "measured"},
		{PID: 33, Comm: "ignored", CPUPct: 100, MetricsStatus: "unsupported"},
	}}
	SetTopProcessSampler(sampler)
	t.Cleanup(func() { SetTopProcessSampler(nil) })

	data, err := NewProcessCollector().Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect returned error: %v", err)
	}
	if sampler.calls != 1 {
		t.Fatalf("process table sampled %d times, want exactly one snapshot per cycle", sampler.calls)
	}

	if got := data.Values["total_count"]; got != 3 {
		t.Errorf("total_count = %#v, want 3 sampled processes", got)
	}
	top, ok := data.Values["top_by_cpu"].([]map[string]interface{})
	if !ok || len(top) != 2 || top[0]["pid"] != 11 || top[1]["pid"] != 22 {
		t.Errorf("top_by_cpu = %#v, want measured rows ordered by CPU", data.Values["top_by_cpu"])
	}
	health, ok := data.Values["process_health"].(map[string]interface{})
	if !ok {
		t.Fatalf("process_health = %#v, want map", data.Values["process_health"])
	}
	if got := health["zombie_count"]; got != 1 {
		t.Errorf("zombie_count = %#v, want 1", got)
	}
	highThread, ok := data.Values["high_thread_count"].([]map[string]interface{})
	if !ok || len(highThread) != 1 {
		t.Fatalf("high_thread_count = %#v, want one process detail row", data.Values["high_thread_count"])
	}
	if got := data.Values["high_thread_count_total"]; got != 1 {
		t.Errorf("high_thread_count_total = %#v, want exact count 1", got)
	}
	if got := highThread[0]["cpu_percent"]; got != float64(1) {
		t.Errorf("high-thread cpu_percent = %#v, want 1", got)
	}
	if got := highThread[0]["memory_mb"]; got != float64(30)/1024 {
		t.Errorf("high-thread memory_mb = %#v, want 30/1024 MB", got)
	}
	critical, ok := health["critical_processes"].([]map[string]interface{})
	if !ok {
		t.Fatalf("critical_processes = %#v, want list", health["critical_processes"])
	}
	postgresFound := false
	for _, entry := range critical {
		if entry["name"] == "postgres" {
			postgresFound = true
			if entry["running"] != true {
				t.Errorf("postgres presence = %#v, want true from shared snapshot", entry["running"])
			}
		}
	}
	if !postgresFound {
		t.Error("critical process results omitted postgres")
	}
}

func TestHighThreadCountIncludesRowsBeyondDisplayCap(t *testing.T) {
	samples := make([]procsampler.ProcessSample, 7)
	for i := range samples {
		samples[i] = procsampler.ProcessSample{PID: i + 1, Threads: 21 + i}
	}
	rows := highThreadProcessesFromSamples(samples)
	if len(rows) != 5 {
		t.Fatalf("detail rows = %d, want the bounded display cap of 5", len(rows))
	}
	if got := highThreadProcessCount(samples); got != 7 {
		t.Fatalf("high-thread total = %d, want all 7 qualifying processes", got)
	}
}

func TestHighThreadProcessesOmitUnsupportedMetrics(t *testing.T) {
	processes := highThreadProcessesFromSamples([]procsampler.ProcessSample{{
		PID: 44, Comm: "unsupported-worker", Threads: 21, MetricsStatus: "unsupported",
	}})
	if len(processes) != 1 {
		t.Fatalf("high-thread processes = %#v, want one thread detail row", processes)
	}
	if processes[0]["pid"] != 44 || processes[0]["name"] != "unsupported-worker" || processes[0]["threads"] != 21 {
		t.Errorf("unsupported high-thread identity = %#v, want PID/name/thread details", processes[0])
	}
	for _, key := range []string{"cpu_percent", "memory_mb"} {
		if _, ok := processes[0][key]; ok {
			t.Errorf("unsupported high-thread row includes %q = %#v", key, processes[0][key])
		}
	}
}

func TestRankProcessSamplesPreservesSnapshot(t *testing.T) {
	snapshot := []procsampler.ProcessSample{
		{PID: 22, CPUPct: 1, RSSKB: 30, MetricsStatus: "measured"},
		{PID: 11, CPUPct: 4, RSSKB: 20, MetricsStatus: "measured"},
		{PID: 33, CPUPct: 100, MetricsStatus: "unsupported"},
	}
	original := append([]procsampler.ProcessSample(nil), snapshot...)

	ranked := rankProcessSamples(snapshot, 10, func(a, b procsampler.ProcessSample) bool {
		return a.CPUPct > b.CPUPct
	})
	if len(ranked) != 2 || ranked[0].PID != 11 || ranked[1].PID != 22 {
		t.Fatalf("ranked samples = %#v, want supported rows in CPU order", ranked)
	}
	for i := range original {
		if snapshot[i] != original[i] {
			t.Fatalf("ranking mutated shared sample at index %d: got %#v, want %#v", i, snapshot[i], original[i])
		}
	}
}
