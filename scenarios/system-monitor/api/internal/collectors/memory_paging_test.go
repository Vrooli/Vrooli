package collectors

import (
	"context"
	"testing"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/procsampler"
)

func TestSwapUsageRejectsFreeBytesAboveNativeCapacity(t *testing.T) {
	collector := NewMemoryCollector()
	got := collector.getSwapUsage(hostinventory.Snapshot{Swap: hostinventory.Swap{TotalBytes: 100, FreeBytes: 101}})
	if got["status"] != "failed" || got["reason"] == "" {
		t.Fatalf("inconsistent swap counters = %#v, want explicit failure", got)
	}
	if got["percent"] != float64(0) {
		t.Fatalf("inconsistent swap percent = %#v, want compatibility placeholder only", got["percent"])
	}
}

type pagingSampler struct{ samples []procsampler.ProcessSample }

func (s pagingSampler) Sample(context.Context) ([]procsampler.ProcessSample, error) {
	return append([]procsampler.ProcessSample(nil), s.samples...), nil
}

func TestGetTopProcessesByPagingRanksFaultsBeforeRSS(t *testing.T) {
	previous := topProcessSampler
	defer func() { topProcessSampler = previous }()
	topProcessSampler = pagingSampler{samples: []procsampler.ProcessSample{
		{PID: 1, Comm: "quiet-large", RSSKB: 900000, MetricsStatus: "measured"},
		{PID: 2, Comm: "faulting-small", RSSKB: 100, MajorFaultsPerSecond: 12, MetricsStatus: "measured"},
	}}
	rankings, err := GetProcessRankings(context.Background(), 1)
	got := rankings.Paging
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "faulting-small" {
		t.Fatalf("paging ranking = %#v", got)
	}
}
