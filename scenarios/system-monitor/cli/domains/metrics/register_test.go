package metrics

import (
	"github.com/vrooli/cli-core/cliapp"
	"strings"
	"testing"
	"time"

	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestProcessTimelineRowsShowSwapValueAndCoverage(t *testing.T) {
	rows := processTimelineRows([]*metricspb.ProcessTimelineEntry{{
		Owner: "unknown", Comm: "worker", SwapKb: 2048,
		SwapMeasuredSamples: 4, SwapUnknownSamples: 1, SampleCount: 5,
	}})
	if len(rows) != 1 {
		t.Fatalf("row count = %d, want 1", len(rows))
	}
	for _, want := range []string{"mean_swap=2.0MB", "4 measured/1 unknown", "samples=5"} {
		if !strings.Contains(rows[0], want) {
			t.Errorf("row %q does not contain %q", rows[0], want)
		}
	}
}

func TestCurrentMetricLinesUseTypedStatesInsteadOfCompatibilityScalars(t *testing.T) {
	observedAt := timestamppb.New(time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC))
	response := &metricspb.MetricsResponse{
		CpuUsage:       99,
		Cpu:            &metricspb.MetricValue{State: &metricspb.MetricValue_Measured{Measured: 0}, Units: "percent", Provenance: "linux/proc/stat", ObservedAt: observedAt},
		MemoryUsage:    99,
		Memory:         &metricspb.MetricValue{State: &metricspb.MetricValue_FailedError{FailedError: "permission denied"}},
		TcpConnections: 500,
		Connections:    &metricspb.MetricValue{State: &metricspb.MetricValue_NotYetSampledReason{NotYetSampledReason: "first counter sample pending"}},
	}
	lines := currentMetricLines(response)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{
		"CPU usage: measured 0.00 percent",
		"source=linux/proc/stat",
		"Memory usage: failed: permission denied",
		"TCP connections: not_yet_sampled: first counter sample pending",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("current metric lines %q missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "99.0%") || strings.Contains(joined, "500") {
		t.Fatalf("compatibility scalars leaked into displayed state: %s", joined)
	}
	if got := cpuMemoryDeltaLine(response); !strings.Contains(got, "unavailable") {
		t.Fatalf("comparison line = %q, want unavailable when memory is failed", got)
	}
}

func TestCPUAndMemoryComparisonRequiresComparableMeasuredUnits(t *testing.T) {
	response := &metricspb.MetricsResponse{
		Cpu:    &metricspb.MetricValue{State: &metricspb.MetricValue_Measured{Measured: 45}, Units: "percent"},
		Memory: &metricspb.MetricValue{State: &metricspb.MetricValue_Measured{Measured: 20}, Units: "percent"},
	}
	if got := cpuMemoryDeltaLine(response); got != "CPU minus memory: 25.0 percentage points" {
		t.Fatalf("comparison line = %q", got)
	}
	response.Memory.Units = "ratio"
	if got := cpuMemoryDeltaLine(response); !strings.Contains(got, "unavailable") {
		t.Fatalf("mismatched units produced a comparison: %q", got)
	}
}

func TestTimelineRowsDoNotTurnMissingStateScalarsIntoMeasurements(t *testing.T) {
	rows := timelineRows([]*metricspb.MetricTimelineSample{{
		CpuUsage: 87, Cpu: &metricspb.MetricValue{State: &metricspb.MetricValue_StaleReason{StaleReason: "collector lost"}},
		MemoryUsage: 92, Memory: &metricspb.MetricValue{State: &metricspb.MetricValue_NotYetSampledReason{NotYetSampledReason: "first sample pending"}},
		TcpConnections: 300, Connections: &metricspb.MetricValue{State: &metricspb.MetricValue_FailedError{FailedError: "permission denied"}},
	}})
	joined := strings.Join(rows, "\n")
	for _, want := range []string{"cpu=stale: collector lost", "memory=not_yet_sampled: first sample pending", "tcp=failed: permission denied"} {
		if !strings.Contains(joined, want) {
			t.Errorf("timeline row %q missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "87.0%") || strings.Contains(joined, "92.0%") || strings.Contains(joined, "tcp=300") {
		t.Fatalf("compatibility scalars leaked into timeline states: %s", joined)
	}
}

func TestStorageIsInventoryUnlessScanExplicit(t *testing.T) {
	req, err := storageRequest("/data", "", false)
	if err != nil || !req.VolumesOnly || req.Mount != "/data" || req.Depth != 0 || req.IncludeFiles {
		t.Fatalf("unexpected inventory %v %v", req, err)
	}
	for _, d := range []string{"", "0", "-1", "5", "1.5", "abc"} {
		if _, err := storageRequest("/", d, true); err == nil {
			t.Fatalf("accepted file walk with depth %q", d)
		}
	}
	req, err = storageRequest("/data", "3", true)
	if err != nil || req.VolumesOnly || req.Depth != 3 || !req.IncludeFiles {
		t.Fatalf("unexpected scan %v %v", req, err)
	}
	line := volumeLine(&metricspb.DiskPartitionInfo{MountPoint: "/offline", Status: "stale", UsePercent: 55, SizeBytes: 1024})
	if strings.Contains(line, "%") || !strings.Contains(line, "stale") {
		t.Fatalf("invalid volume reading %q", line)
	}
}

func TestProcessInterval(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "window", Default: "5m"}, {Name: "start-utc"}, {Name: "end-utc"}}}
	const start, end = "2026-12-15T06:00:00.000Z", "2026-12-15T07:00:00.000Z"
	interval := func(args ...string) (*metricspb.GetProcessTimelineRequest, error) {
		ctx, err := cliapp.NewTestRunContextFromArgs(schema, args, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return processInterval(ctx)
	}
	if req, err := interval(); err != nil || req.GetWindowSeconds() != 300 {
		t.Fatalf("default: %v %v", req, err)
	}
	if req, err := interval("--start-utc", start, "--end-utc", end); err != nil || req.WindowSeconds != nil || req.EndUtc.AsTime().Sub(req.StartUtc.AsTime()) != time.Hour {
		t.Fatalf("absolute: %v %v", req, err)
	}
	for _, args := range [][]string{{"--start-utc", start}, {"--end-utc", end}, {"--start-utc", end, "--end-utc", start}, {"--start-utc", start, "--end-utc", end, "--window", "5m"}, {"--start-utc", start, "--end-utc", "2026-12-17T06:00:00Z"}} {
		if _, err := interval(args...); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
