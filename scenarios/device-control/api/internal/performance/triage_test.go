package performance

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func f64(v float64) *float64 { return &v }
func i64(v int64) *int64     { return &v }
func i(v int) *int           { return &v }

func TestTriageHealthySnapshotHasNoFindings(t *testing.T) {
	report := Triage(strategy.PerformanceSnapshot{
		CPU:     &strategy.CPUPerformance{Cores: 4, BusyPercent: f64(20), Load1: f64(1.5)},
		Memory:  &strategy.MemoryPerformance{TotalKB: i64(2_000_000), AvailableKB: i64(1_000_000)},
		Storage: &strategy.StoragePerformance{UsedPercent: f64(40)},
		Thermal: &strategy.ThermalPerformance{StatusLevel: i(0)},
	})
	require.Equal(t, "healthy", report.Verdict)
	require.Empty(t, report.Findings)
}

func TestTriageExplainsLoadWithoutFlaggingSaturation(t *testing.T) {
	report := Triage(strategy.PerformanceSnapshot{
		CPU: &strategy.CPUPerformance{Cores: 4, BusyPercent: f64(18), Load1: f64(56), UninterruptibleThreads: i(55)},
	})
	require.Len(t, report.Findings, 1)
	require.Equal(t, SeverityInfo, report.Findings[0].Severity, "a driver-thread load must not be a warning")
	require.Equal(t, "healthy", report.Verdict, "an info finding does not degrade the verdict")
}

func TestTriageFlagsRealSaturation(t *testing.T) {
	report := Triage(strategy.PerformanceSnapshot{
		CPU: &strategy.CPUPerformance{Cores: 4, BusyPercent: f64(95), Load1: f64(8), UserPercent: f64(90)},
	})
	require.Equal(t, "degraded", report.Verdict)
	require.Equal(t, SeverityCritical, report.Findings[0].Severity)
}

func TestTriageFlagsMemoryAndStorageAndProcess(t *testing.T) {
	report := Triage(strategy.PerformanceSnapshot{
		CPU:     &strategy.CPUPerformance{Cores: 4, BusyPercent: f64(30)},
		Memory:  &strategy.MemoryPerformance{TotalKB: i64(1_000_000), AvailableKB: i64(100_000), SwapTotalKB: i64(500_000), SwapFreeKB: i64(100_000)},
		Storage: &strategy.StoragePerformance{UsedPercent: f64(92), FreeKB: i64(100)},
		Processes: []strategy.ProcessPerformance{
			{PID: 100, Package: "com.example.hog", CPUPercent: f64(150)},
		},
	})
	categories := map[string]bool{}
	for _, f := range report.Findings {
		categories[f.Category] = true
	}
	require.True(t, categories["memory"], "low memory is a finding")
	require.True(t, categories["storage"], "near-full storage is a finding")
	require.True(t, categories["process"], "a per-core hog is a finding")
	require.Equal(t, "watch", report.Verdict)
	require.Len(t, report.TopCPU, 1)
}

func TestCompareReportsImprovement(t *testing.T) {
	before := strategy.PerformanceSnapshot{
		CPU:    &strategy.CPUPerformance{BusyPercent: f64(80), IdlePercent: f64(20)},
		Memory: &strategy.MemoryPerformance{AvailableKB: i64(100_000), SwapTotalKB: i64(500_000), SwapFreeKB: i64(100_000)},
	}
	after := strategy.PerformanceSnapshot{
		CPU:    &strategy.CPUPerformance{BusyPercent: f64(30), IdlePercent: f64(70)},
		Memory: &strategy.MemoryPerformance{AvailableKB: i64(400_000), SwapTotalKB: i64(500_000), SwapFreeKB: i64(480_000)},
	}
	comparison := Compare("tv", before, after)
	require.Equal(t, "improved", comparison.Verdict)
	require.Contains(t, comparison.Improved, "cpu.busy_percent")
	require.Contains(t, comparison.Improved, "memory.swap_used_kb")
	require.Empty(t, comparison.Regressed)
}

func TestCompareIgnoresUnobservedMetrics(t *testing.T) {
	before := strategy.PerformanceSnapshot{CPU: &strategy.CPUPerformance{BusyPercent: f64(80)}}
	after := strategy.PerformanceSnapshot{CPU: &strategy.CPUPerformance{BusyPercent: f64(50)}}
	comparison := Compare("tv", before, after)
	require.Len(t, comparison.Deltas, 1, "only the shared metric is compared")
	require.Equal(t, "cpu.busy_percent", comparison.Deltas[0].Metric)
}
