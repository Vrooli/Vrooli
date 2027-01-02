// Package performance turns a device-agnostic performance snapshot into a
// ranked, honest triage and compares two snapshots. It reads only the neutral
// strategy.PerformanceSnapshot vocabulary, so the same judgement applies to a
// TV, a phone or any future transport; the collector stays device-specific.
package performance

import (
	"fmt"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityWarning  Severity = "warning"
	SeverityInfo     Severity = "info"
)

// Finding is one ranked observation with the evidence that produced it and a
// safe, bounded next step. A finding never asserts a cause it did not observe.
type Finding struct {
	Severity       Severity `json:"severity"`
	Category       string   `json:"category"`
	Subject        string   `json:"subject,omitempty"`
	Message        string   `json:"message"`
	Evidence       string   `json:"evidence,omitempty"`
	Recommendation string   `json:"recommendation,omitempty"`
}

// Report is the triage of one snapshot.
type Report struct {
	Verdict   string                        `json:"verdict"`
	Findings  []Finding                     `json:"findings"`
	TopCPU    []strategy.ProcessPerformance `json:"top_cpu,omitempty"`
	TopMemory []strategy.ProcessPerformance `json:"top_memory,omitempty"`
}

const (
	// A process using more than this share of total CPU capacity is called out.
	hotProcessCPUPercent = 25.0
	// Below this available-memory share the device is under real pressure.
	lowAvailableMemoryPercent = 15.0
	// Above this storage use the writable volume is nearly full.
	highStorageUsedPercent = 85.0
	// Thermal levels at or above this are severe.
	severeThermalLevel = 3
)

// Triage ranks what is wrong with a snapshot. It is deliberately conservative:
// an unobserved metric produces no finding, and a high load average with an
// idle CPU and many uninterruptible threads is explained rather than flagged,
// because a TV or embedded SoC keeps vendor driver threads in D sleep.
func Triage(s strategy.PerformanceSnapshot) Report {
	var findings []Finding
	report := Report{Verdict: "healthy"}

	if cpu := s.CPU; cpu != nil {
		if cpu.BusyPercent != nil {
			busy := *cpu.BusyPercent
			switch {
			case busy >= 90:
				findings = append(findings, Finding{SeverityCritical, "cpu", "busy_percent",
					fmt.Sprintf("CPU is saturated at %.1f%% busy", busy),
					fmt.Sprintf("user %.1f%%, system %.1f%%, io %.1f%%", deref(cpu.UserPercent), deref(cpu.SystemPercent), deref(cpu.IOPercent)),
					"Find and stop the dominant consumer in top_cpu, or move it off the device."})
			case busy >= 75:
				findings = append(findings, Finding{SeverityWarning, "cpu", "busy_percent",
					fmt.Sprintf("CPU is heavily loaded at %.1f%% busy", busy),
					fmt.Sprintf("user %.1f%%, system %.1f%%", deref(cpu.UserPercent), deref(cpu.SystemPercent)),
					"Watch the top_cpu list; a single sustained consumer usually explains this."})
			}
		}
		if cpu.Load1 != nil && cpu.Cores > 0 && *cpu.Load1 > float64(cpu.Cores) {
			busy := deref(cpu.BusyPercent)
			dstate := 0
			if cpu.UninterruptibleThreads != nil {
				dstate = *cpu.UninterruptibleThreads
			}
			if busy < 60 && dstate > 0 {
				findings = append(findings, Finding{SeverityInfo, "cpu", "load1",
					fmt.Sprintf("Load average %.1f exceeds %d cores while the CPU is only %.1f%% busy", *cpu.Load1, cpu.Cores, busy),
					fmt.Sprintf("%d threads are in uninterruptible (D) sleep, which counts toward load but consumes no CPU", dstate),
					"Do not treat this load average as saturation; it is normal for embedded driver threads."})
			} else {
				findings = append(findings, Finding{SeverityWarning, "cpu", "load1",
					fmt.Sprintf("Load average %.1f exceeds %d cores", *cpu.Load1, cpu.Cores),
					fmt.Sprintf("CPU is %.1f%% busy", busy),
					"Reduce the dominant consumer or the number of concurrent processes."})
			}
		}
	}

	if mem := s.Memory; mem != nil && mem.TotalKB != nil && *mem.TotalKB > 0 {
		available := mem.AvailableKB
		if available == nil {
			available = mem.FreeKB
		}
		if available != nil {
			percent := float64(*available) * 100 / float64(*mem.TotalKB)
			if percent < lowAvailableMemoryPercent {
				severity := SeverityWarning
				if percent < 8 {
					severity = SeverityCritical
				}
				findings = append(findings, Finding{severity, "memory", "available",
					fmt.Sprintf("Only %.1f%% of memory is available", percent),
					fmt.Sprintf("%.1f MB of %.1f MB free", float64(*available)/1024, float64(*mem.TotalKB)/1024),
					"Trim background applications; the top_memory list names the largest holders."})
			}
		}
		if mem.SwapTotalKB != nil && mem.SwapFreeKB != nil && *mem.SwapTotalKB > 0 {
			usedSwap := *mem.SwapTotalKB - *mem.SwapFreeKB
			usedPercent := float64(usedSwap) * 100 / float64(*mem.SwapTotalKB)
			if usedPercent >= 25 {
				findings = append(findings, Finding{SeverityWarning, "memory", "swap",
					fmt.Sprintf("%.1f%% of swap is in use", usedPercent),
					fmt.Sprintf("%.1f MB swapped of %.1f MB", float64(usedSwap)/1024, float64(*mem.SwapTotalKB)/1024),
					"Swap use slows every app launch; reducing resident processes frees it."})
			}
		}
	}

	if st := s.Storage; st != nil && st.UsedPercent != nil {
		if *st.UsedPercent >= highStorageUsedPercent {
			findings = append(findings, Finding{SeverityWarning, "storage", "used_percent",
				fmt.Sprintf("Storage is %.1f%% full", *st.UsedPercent),
				fmt.Sprintf("mount %s, %.1f GB free", st.Mount, float64(deref64(st.FreeKB))/1024/1024),
				"Remove unused applications and cached media; a near-full volume degrades the whole device."})
		}
	}

	if th := s.Thermal; th != nil && th.StatusLevel != nil && *th.StatusLevel >= severeThermalLevel {
		findings = append(findings, Finding{SeverityWarning, "thermal", "status",
			fmt.Sprintf("Thermal status is %s (%d)", th.Status, *th.StatusLevel),
			"vendor thermal service",
			"Reduce sustained load; throttling will cap performance until the device cools."})
	}

	if cpu := s.CPU; cpu != nil && cpu.Cores > 0 {
		for _, p := range s.Processes {
			share := deref(p.CPUPercent)
			perCore := share / float64(cpu.Cores)
			if perCore >= hotProcessCPUPercent {
				findings = append(findings, Finding{SeverityWarning, "process", label(p),
					fmt.Sprintf("%s is using %.1f%% of one core", label(p), share),
					fmt.Sprintf("pid %d, %.1f%% of total capacity", p.PID, perCore),
					"If it is not required, stop or disable it and re-measure."})
			}
		}
	}

	sort.SliceStable(findings, func(i, j int) bool { return severityRank(findings[i].Severity) < severityRank(findings[j].Severity) })
	report.Findings = findings
	report.Verdict = verdict(findings)
	report.TopCPU = topBy(s.Processes, 8, func(p strategy.ProcessPerformance) float64 { return deref(p.CPUPercent) })
	report.TopMemory = topBy(s.Processes, 8, func(p strategy.ProcessPerformance) float64 { return float64(deref64(p.RSSKB)) })
	return report
}

func verdict(findings []Finding) string {
	worst := ""
	for _, f := range findings {
		if f.Severity == SeverityCritical {
			return "degraded"
		}
		if f.Severity == SeverityWarning {
			worst = "watch"
		}
	}
	if worst == "" {
		return "healthy"
	}
	return worst
}

func severityRank(s Severity) int {
	switch s {
	case SeverityCritical:
		return 0
	case SeverityWarning:
		return 1
	default:
		return 2
	}
}

// MetricDelta is one before/after measurement of a shared metric.
type MetricDelta struct {
	Metric      string  `json:"metric"`
	Unit        string  `json:"unit,omitempty"`
	Before      float64 `json:"before"`
	After       float64 `json:"after"`
	Delta       float64 `json:"delta"`
	BetterLower bool    `json:"better_lower"`
	Improved    bool    `json:"improved"`
}

// Comparison reports what changed between two snapshots. Only metrics observed
// in both are compared, so an unobserved metric never fabricates a change.
type Comparison struct {
	DeviceID  string        `json:"device_id,omitempty"`
	Deltas    []MetricDelta `json:"deltas"`
	Improved  []string      `json:"improved"`
	Regressed []string      `json:"regressed"`
	Verdict   string        `json:"verdict"`
}

func Compare(deviceID string, before, after strategy.PerformanceSnapshot) Comparison {
	var deltas []MetricDelta
	add := func(metric, unit string, b, a *float64, betterLower bool) {
		if b == nil || a == nil {
			return
		}
		delta := *a - *b
		improved := (delta < 0) == betterLower && delta != 0
		deltas = append(deltas, MetricDelta{Metric: metric, Unit: unit, Before: *b, After: *a, Delta: delta, BetterLower: betterLower, Improved: improved})
	}
	add("cpu.busy_percent", "%", cpuBusy(before.CPU), cpuBusy(after.CPU), true)
	add("cpu.idle_percent", "%", cpuIdle(before.CPU), cpuIdle(after.CPU), false)
	add("memory.available_kb", "kb", memAvailable(before.Memory), memAvailable(after.Memory), false)
	add("memory.swap_used_kb", "kb", memSwapUsed(before.Memory), memSwapUsed(after.Memory), true)
	add("storage.used_percent", "%", storageUsed(before.Storage), storageUsed(after.Storage), true)
	add("thermal.status_level", "level", thermalLevel(before.Thermal), thermalLevel(after.Thermal), true)

	comparison := Comparison{DeviceID: deviceID, Deltas: deltas}
	for _, d := range deltas {
		if d.Delta == 0 {
			continue
		}
		if d.Improved {
			comparison.Improved = append(comparison.Improved, d.Metric)
		} else {
			comparison.Regressed = append(comparison.Regressed, d.Metric)
		}
	}
	switch {
	case len(comparison.Improved) > 0 && len(comparison.Regressed) == 0:
		comparison.Verdict = "improved"
	case len(comparison.Regressed) > 0 && len(comparison.Improved) == 0:
		comparison.Verdict = "regressed"
	case len(comparison.Improved) > 0 && len(comparison.Regressed) > 0:
		comparison.Verdict = "mixed"
	default:
		comparison.Verdict = "unchanged"
	}
	return comparison
}

func topBy(processes []strategy.ProcessPerformance, n int, weight func(strategy.ProcessPerformance) float64) []strategy.ProcessPerformance {
	ranked := append([]strategy.ProcessPerformance(nil), processes...)
	sort.SliceStable(ranked, func(i, j int) bool { return weight(ranked[i]) > weight(ranked[j]) })
	if len(ranked) > n {
		ranked = ranked[:n]
	}
	return ranked
}

func label(p strategy.ProcessPerformance) string {
	if p.Package != "" {
		return p.Package
	}
	if p.Command != "" {
		return p.Command
	}
	return fmt.Sprintf("pid %d", p.PID)
}

func deref(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func deref64(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

// Nil-safe accessors keep Compare readable without methods on another
// package's types.
func cpuBusy(c *strategy.CPUPerformance) *float64 {
	if c == nil {
		return nil
	}
	return c.BusyPercent
}

func cpuIdle(c *strategy.CPUPerformance) *float64 {
	if c == nil {
		return nil
	}
	return c.IdlePercent
}

func memAvailable(m *strategy.MemoryPerformance) *float64 {
	if m == nil || m.AvailableKB == nil {
		return nil
	}
	v := float64(*m.AvailableKB)
	return &v
}

func memSwapUsed(m *strategy.MemoryPerformance) *float64 {
	if m == nil || m.SwapTotalKB == nil || m.SwapFreeKB == nil {
		return nil
	}
	used := float64(*m.SwapTotalKB - *m.SwapFreeKB)
	return &used
}

func storageUsed(s *strategy.StoragePerformance) *float64 {
	if s == nil {
		return nil
	}
	return s.UsedPercent
}

func thermalLevel(t *strategy.ThermalPerformance) *float64 {
	if t == nil || t.StatusLevel == nil {
		return nil
	}
	f := float64(*t.StatusLevel)
	return &f
}

// FormatSummary is a compact, human-readable one-liner for a report.
func FormatSummary(deviceID string, report Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s", deviceID, report.Verdict)
	if len(report.Findings) > 0 {
		fmt.Fprintf(&b, " (%d findings, worst=%s)", len(report.Findings), report.Findings[0].Severity)
	}
	return b.String()
}
