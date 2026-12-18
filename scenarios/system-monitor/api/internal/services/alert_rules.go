package services

// DOC: docs/concepts/ARCHITECTURE.md#alerting

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

// Alert-condition severities. Condition alerts use two levels; legacy
// threshold-violation events keep their low/medium/high/critical scale.
const (
	SeverityWarning  = "warning"
	SeverityCritical = "critical"
)

// Rule evaluation states. An unsupported or failed rule neither opens nor
// resolves alerts: absence of evidence is not a clear condition.
const (
	RuleSupported   = "supported"
	RuleUnsupported = "unsupported"
	RuleFailed      = "failed"
)

// Built-in rule identifiers.
const (
	RuleMetricsSnapshot     = "metrics_snapshot"
	RuleCPUUsage            = "cpu_usage"
	RuleMemoryUsage         = "memory_usage"
	RuleTCPConnections      = "tcp_connections"
	RuleGPUUsage            = "gpu_usage"
	RuleMemoryPressure      = "memory_pressure"
	RuleOrphanedAgents      = "orphaned_agents"
	RuleSustainedProcessCPU = "sustained_process_cpu"
	RuleGPUCapableWorkOnCPU = "gpu_capable_work_on_cpu"
	RuleOwnerActionAge      = "owner_action_age"
)

// hostKey is the dedup key for host-wide rules.
const hostKey = "host"

// Default rule boundaries remain available for fixtures; runtime evaluation
// reads the operator-configured values from Settings.
const (
	GPUUsageWarning               = 90.0
	TCPConnectionsCritical        = 20_000
	TCPConnectionsWarning         = 5_000
	tcpGrowthFloor                = 500
	tcpGrowthMinSamples           = 5
	tcpGrowthFactor               = 2
	tcpGrowthWindow               = 10 * time.Minute
	metricsSnapshotStaleIntervals = 10
)

// AlertSnapshot is everything one evaluation pass reads. It is gathered once
// per pass so every rule sees the same instant.
type AlertSnapshot struct {
	Now            time.Time
	Settings       Settings
	Metrics        *models.MetricsResponse
	MetricsErr     error
	MemoryPressure *models.MemoryPressure
	PressureErr    error
}

// AlertCondition is one rule key whose condition currently holds.
type AlertCondition struct {
	Key        string
	Severity   string
	Message    string
	MetricName string
	Value      float64
	Threshold  float64
	Details    map[string]interface{}
}

// RuleEvaluation is a rule's verdict for one pass. Conditions lists only the
// keys whose condition currently holds; a supported rule with no conditions
// is a clear observation.
type RuleEvaluation struct {
	// PartialReason allows positive observations to advance while preventing
	// unobserved keys from acquiring evidence of recovery.
	PartialReason  string
	WarningPercent float64
	Status         string
	Reason         string
	Conditions     []AlertCondition
}

// AlertRule evaluates one condition family against a snapshot.
type AlertRule interface {
	ID() string
	Evaluate(ctx context.Context, snapshot AlertSnapshot) RuleEvaluation
}

func unsupportedRule(reason string) RuleEvaluation {
	return RuleEvaluation{Status: RuleUnsupported, Reason: reason}
}

func failedRule(reason string) RuleEvaluation {
	return RuleEvaluation{Status: RuleFailed, Reason: reason}
}

func clearRule() RuleEvaluation { return RuleEvaluation{Status: RuleSupported} }

func activeRule(conditions ...AlertCondition) RuleEvaluation {
	return RuleEvaluation{Status: RuleSupported, Conditions: conditions}
}

// DefaultAlertRules returns the built-in host rules. The CPU, memory and GPU
// boundaries are the ones the CLI previously applied client-side; the TCP rule
// is the dashboard's former level-plus-growth rule.
func DefaultAlertRules() []AlertRule {
	return []AlertRule{
		metricsSnapshotRule{},
		cpuUsageRule{},
		memoryUsageRule{},
		&tcpConnectionsRule{},
		gpuUsageRule{},
		memoryPressureRule{},
	}
}

// ProcessTimelineSource supplies bounded, owner-attributed process history.
// *MonitorService satisfies it using the existing process-sample store.
type ProcessTimelineSource interface {
	GetProcessTimelineRanked(ctx context.Context, window time.Duration, owner string, top int, rank string) ([]repository.ProcessTimelineEntry, error)
}

const (
	sustainedProcessCPUWindow = 15 * time.Minute
	// Leave time for the evaluator's independent sustain window while keeping
	// the end-to-end detection bound within the 15-minute incident objective.
	// Eight minutes leaves room for a completed-minute replay to suppress the
	// current partial rollup minute while retaining the five-minute evaluator
	// sustain and the 15-minute incident detection objective.
	sustainedProcessCPUMinimumAge   = 8 * time.Minute
	sustainedProcessCPUMaximumStale = time.Minute
	sustainedProcessCPUPercent      = 90.0
	sustainedProcessCPUTop          = repository.MaxProcessTimelineGroups
)

type sustainedProcessCPURule struct {
	source ProcessTimelineSource
}

// NewSustainedProcessCPURule detects sampled owner/command groups averaging
// at least 90% of one logical CPU. It reports only; host
// remediation remains in the control plane, and it never stops a process.
func NewSustainedProcessCPURule(source ProcessTimelineSource) AlertRule {
	return sustainedProcessCPURule{source: source}
}

func (sustainedProcessCPURule) ID() string { return RuleSustainedProcessCPU }

func (r sustainedProcessCPURule) Evaluate(ctx context.Context, snap AlertSnapshot) RuleEvaluation {
	if r.source == nil {
		return unsupportedRule("owner-attributed process timeline is not configured")
	}
	entries, err := r.source.GetProcessTimelineRanked(ctx, sustainedProcessCPUWindow, "", sustainedProcessCPUTop, "cpu_seconds")
	if err != nil {
		return failedRule("read owner-attributed process timeline: " + err.Error())
	}
	if len(entries) == 0 {
		return unsupportedRule("no owner-attributed process samples are available")
	}
	possiblyTruncated := len(entries) >= sustainedProcessCPUTop
	var partial string
	fresh := false
	var conditions []AlertCondition
	for _, entry := range entries {
		if entry.Owner == "" || entry.Comm == "" || entry.FirstSeen.IsZero() || entry.LastSeen.IsZero() ||
			entry.FirstSeen.After(entry.LastSeen) || entry.LastSeen.After(snap.Now) || entry.SampleCount < 1 ||
			math.IsNaN(entry.CPUPct) || math.IsInf(entry.CPUPct, 0) || entry.CPUPct < 0 ||
			math.IsNaN(entry.CPUSeconds) || math.IsInf(entry.CPUSeconds, 0) || entry.CPUSeconds < 0 ||
			math.IsNaN(entry.MaxCPUPct) || math.IsInf(entry.MaxCPUPct, 0) || entry.MaxCPUPct < 0 {
			partial = "process timeline contains invalid observations"
			continue
		}
		if snap.Now.Sub(entry.LastSeen) > sustainedProcessCPUMaximumStale {
			continue
		}
		fresh = true
		if entry.LastSeen.Sub(entry.FirstSeen) < sustainedProcessCPUMinimumAge || entry.SampleCount < 10 || entry.CPUPct < sustainedProcessCPUPercent {
			continue
		}
		owner := entry.Owner
		messageOwner := owner
		if owner == "unknown" {
			messageOwner = "unattributed"
		}
		message := fmt.Sprintf("%s process group %s averaged %.1f%% CPU for at least %s; last observed %s ago.", messageOwner, entry.Comm, entry.CPUPct, sustainedProcessCPUMinimumAge, snap.Now.Sub(entry.LastSeen).Round(time.Second))
		conditions = append(conditions, AlertCondition{
			Key:        owner + ":" + entry.Comm,
			Severity:   SeverityCritical,
			Message:    message,
			MetricName: "process_cpu_percent",
			Value:      entry.CPUPct,
			Threshold:  sustainedProcessCPUPercent,
			Details: map[string]interface{}{
				"owner":              owner,
				"command":            entry.Comm,
				"sample_count":       entry.SampleCount,
				"first_seen":         entry.FirstSeen.UTC().Format(time.RFC3339Nano),
				"last_seen":          entry.LastSeen.UTC().Format(time.RFC3339Nano),
				"cpu_percent":        entry.CPUPct,
				"max_cpu_pct":        entry.MaxCPUPct,
				"cpu_seconds":        entry.CPUSeconds,
				"rss_kb":             entry.RSSKB,
				"possibly_truncated": possiblyTruncated,
			},
		})
	}
	if possiblyTruncated {
		partial = "owner-attributed process timeline reached its bounded result limit"
	}
	if partial != "" && len(conditions) == 0 {
		return unsupportedRule(partial)
	}
	if !fresh {
		return unsupportedRule("no fresh process samples are available")
	}
	result := activeRule(conditions...)
	result.PartialReason = partial
	return result
}

// ruleMetricValue returns a numeric value only when the measurement has a
// valid source and a fresh observation witness. Legacy scalars do not carry
// enough evidence to support an alert decision.
func ruleMetricValue(state models.MetricState, legacy float64, snap AlertSnapshot, units string, minValue, maxValue float64) (float64, RuleEvaluation, bool) {
	switch state.Status {
	case "", "measured":
		value := state.Value
		observedAt := state.ObservedAt
		if state.Status == "" {
			value = legacy
			observedAt = snap.Metrics.Timestamp
		} else if state.Units != units {
			return 0, failedRule(fmt.Sprintf("metric unit is %q; expected %q", state.Units, units)), false
		}
		if state.Provenance == "" {
			return 0, failedRule("measured metric is missing its source provenance"), false
		}
		if math.IsNaN(value) || math.IsInf(value, 0) || value < minValue || value > maxValue {
			return 0, failedRule(fmt.Sprintf("metric value %v is outside the valid %s range", value, units)), false
		}
		if snap.Now.IsZero() || observedAt.IsZero() {
			return 0, failedRule("measured metric is missing its observation time"), false
		}
		if observedAt.After(snap.Now) {
			return 0, failedRule("metric observation time is in the future"), false
		}
		interval := time.Duration(snap.Settings.MetricCollectionInterval) * time.Second
		if interval <= 0 {
			interval = time.Duration(defaultSettings.MetricCollectionInterval) * time.Second
		}
		maxAge := 2 * interval
		if age := snap.Now.Sub(observedAt); age > maxAge {
			return 0, failedRule(fmt.Sprintf("metric observation is stale (%s old; freshness limit %s)", age.Round(time.Second), maxAge)), false
		}
		return value, RuleEvaluation{}, true
	case "unsupported":
		return 0, unsupportedRule(state.Reason), false
	default:
		reason := state.Reason
		if reason == "" {
			reason = "metric state is " + state.Status
		}
		return 0, failedRule(reason), false
	}
}

func mergeDetails(base, additional map[string]interface{}) map[string]interface{} {
	for key, value := range additional {
		base[key] = value
	}
	return base
}

func metricEvidenceDetails(state models.MetricState, snapshot *models.MetricsResponse, expectedUnits string) map[string]interface{} {
	observedAt := state.ObservedAt
	if observedAt.IsZero() && snapshot != nil {
		observedAt = snapshot.Timestamp
	}
	provenance := state.Provenance
	if provenance == "" {
		provenance = "system-monitor/legacy-scalar"
	}
	units := state.Units
	if units == "" {
		units = expectedUnits
	}
	details := map[string]interface{}{
		"observation_status":     "measured",
		"observation_provenance": provenance,
		"observation_units":      units,
	}
	if !observedAt.IsZero() {
		details["observation_observed_at"] = observedAt.UTC().Format(time.RFC3339Nano)
	}
	if state.CycleID != "" {
		details["observation_cycle_id"] = state.CycleID
	}
	if state.FreshnessSeconds > 0 {
		details["observation_freshness_seconds"] = state.FreshnessSeconds
	}
	return details
}

// metricsSnapshotRule raises a critical alert when the monitor has no usable
// snapshot: none at all, a read error, or one frozen for longer than ten
// collection intervals (the monitor has stopped collecting).
type metricsSnapshotRule struct{}

func (metricsSnapshotRule) ID() string { return RuleMetricsSnapshot }

func (metricsSnapshotRule) Evaluate(_ context.Context, snap AlertSnapshot) RuleEvaluation {
	condition := AlertCondition{Key: hostKey, Severity: SeverityCritical, MetricName: RuleMetricsSnapshot}
	switch {
	case snap.MetricsErr != nil:
		condition.Message = "No metrics snapshot is available: " + snap.MetricsErr.Error()
		return activeRule(condition)
	case snap.Metrics == nil:
		condition.Message = "No metrics snapshot is available."
		return activeRule(condition)
	}
	if snap.Now.IsZero() {
		condition.Message = "The metrics snapshot cannot be evaluated because the current observation time is unavailable."
		return activeRule(condition)
	}
	if snap.Metrics.Timestamp.IsZero() {
		condition.Message = "The latest metrics snapshot has no observation time; collection health is unknown."
		return activeRule(condition)
	}
	if snap.Metrics.Timestamp.After(snap.Now.Add(5 * time.Second)) {
		condition.Message = "The latest metrics snapshot is dated implausibly in the future; collection health is unknown."
		return activeRule(condition)
	}
	interval := time.Duration(snap.Settings.MetricCollectionInterval) * time.Second
	if interval <= 0 {
		interval = time.Duration(defaultSettings.MetricCollectionInterval) * time.Second
	}
	staleIntervals := snap.Settings.MetricsSnapshotStaleIntervals
	if staleIntervals <= 0 {
		staleIntervals = metricsSnapshotStaleIntervals
	}
	if snap.Now.Sub(snap.Metrics.Timestamp) > time.Duration(staleIntervals)*interval {
		age := snap.Now.Sub(snap.Metrics.Timestamp).Round(time.Second)
		condition.Message = fmt.Sprintf("The latest metrics snapshot is %s old; collection has stopped.", age)
		condition.Value = age.Seconds()
		return activeRule(condition)
	}
	return clearRule()
}

// Report the warning boundary independently of the threshold that triggered
// a condition. A critical reading and a clear reading use the same scale.
func evaluateUsagePercent(warning, critical float64, condition AlertCondition) RuleEvaluation {
	result := clearRule()
	result.WarningPercent = warning
	if condition.Value >= warning {
		condition.Severity, condition.Threshold = SeverityWarning, warning
		if critical > warning && condition.Value >= critical {
			condition.Severity, condition.Threshold = SeverityCritical, critical
		}
		result.Conditions = []AlertCondition{condition}
	}
	return result
}

type cpuUsageRule struct{}

func (cpuUsageRule) ID() string { return RuleCPUUsage }

func (cpuUsageRule) Evaluate(_ context.Context, snap AlertSnapshot) RuleEvaluation {
	if snap.Metrics == nil {
		return failedRule("no metrics snapshot")
	}
	value, refused, ok := ruleMetricValue(snap.Metrics.CPUState, snap.Metrics.CPUUsage, snap, "percent", 0, 100)
	if !ok {
		return refused
	}
	threshold := snap.Settings.CPUThreshold
	if threshold <= 0 {
		threshold = defaultSettings.CPUThreshold
	}
	message := fmt.Sprintf("CPU usage is %.1f%% against a %.1f%% threshold.", value, threshold)
	critical := snap.Settings.CPUCriticalPercent
	if critical <= threshold {
		critical = threshold + 10
	}
	return evaluateUsagePercent(threshold, critical, AlertCondition{
		Key: hostKey, Message: message, MetricName: "cpu_usage_percent", Value: value,
		Details: metricEvidenceDetails(snap.Metrics.CPUState, snap.Metrics, "percent"),
	})
}

type memoryUsageRule struct{}

func (memoryUsageRule) ID() string { return RuleMemoryUsage }

func (memoryUsageRule) Evaluate(_ context.Context, snap AlertSnapshot) RuleEvaluation {
	if snap.Metrics == nil {
		return failedRule("no metrics snapshot")
	}
	value, refused, ok := ruleMetricValue(snap.Metrics.MemoryState, snap.Metrics.MemoryUsage, snap, "percent", 0, 100)
	if !ok {
		return refused
	}
	threshold := snap.Settings.MemoryThreshold
	if threshold <= 0 {
		threshold = defaultSettings.MemoryThreshold
	}
	message := fmt.Sprintf("Memory usage is %.1f%% against a %.1f%% threshold.", value, threshold)
	critical := snap.Settings.MemoryCriticalPercent
	if critical <= threshold {
		critical = threshold + 5
	}
	return evaluateUsagePercent(threshold, critical, AlertCondition{
		Key: hostKey, Message: message, MetricName: "memory_usage_percent", Value: value,
		Details: metricEvidenceDetails(snap.Metrics.MemoryState, snap.Metrics, "percent"),
	})
}

// tcpConnectionsRule flags a high connection level and a leak-shaped climb.
// A leak is a shape, not a level: it climbs monotonically from a
// normal-looking baseline (2026-08-21: 57,706 connections, 93% held by one
// leaking process), so sustained growth warns before the level does.
type tcpConnectionsRule struct {
	mu      sync.Mutex
	samples []tcpSample
}

type tcpSample struct {
	at    time.Time
	value float64
}

func (*tcpConnectionsRule) ID() string { return RuleTCPConnections }

func (r *tcpConnectionsRule) Evaluate(_ context.Context, snap AlertSnapshot) RuleEvaluation {
	if snap.Metrics == nil {
		return failedRule("no metrics snapshot")
	}
	value, refused, ok := ruleMetricValue(snap.Metrics.ConnectionsState, float64(snap.Metrics.TCPConnections), snap, "count", 0, math.MaxFloat64)
	if !ok {
		// An unread count is not a sample; the growth window keeps only
		// measured points.
		return refused
	}
	warning := snap.Settings.TCPConnectionsWarning
	if warning <= 0 {
		warning = TCPConnectionsWarning
	}
	critical := snap.Settings.TCPConnectionsCritical
	if critical <= warning {
		critical = TCPConnectionsCritical
	}
	window := time.Duration(snap.Settings.TCPGrowthWindowSeconds) * time.Second
	if window <= 0 {
		window = tcpGrowthWindow
	}
	floor := snap.Settings.TCPGrowthFloor
	if floor <= 0 {
		floor = tcpGrowthFloor
	}
	minSamples := snap.Settings.TCPGrowthMinSamples
	if minSamples < 2 {
		minSamples = tcpGrowthMinSamples
	}
	factor := snap.Settings.TCPGrowthFactor
	if factor <= 1 {
		factor = tcpGrowthFactor
	}
	r.mu.Lock()
	r.samples = append(r.samples, tcpSample{at: snap.Now, value: value})
	cutoff := snap.Now.Add(-window)
	kept := r.samples[:0]
	for _, sample := range r.samples {
		if !sample.at.Before(cutoff) {
			kept = append(kept, sample)
		}
	}
	r.samples = kept
	history := make([]float64, len(kept))
	for i, sample := range kept {
		history[i] = sample.value
	}
	r.mu.Unlock()

	var severity string
	var reasons []string
	boundary := 0.0
	switch {
	case value >= float64(critical):
		severity, boundary = SeverityCritical, float64(critical)
		reasons = append(reasons, fmt.Sprintf("%d established connections (>= %d)", int(value), critical))
	case value >= float64(warning):
		severity, boundary = SeverityWarning, float64(warning)
		reasons = append(reasons, fmt.Sprintf("%d established connections (>= %d)", int(value), warning))
	}
	growing := sustainedConnectionGrowth(history, floor, minSamples, factor)
	if growing {
		if severity == "" {
			severity = SeverityWarning
		}
		reasons = append(reasons, fmt.Sprintf("connection count climbing steadily (%d -> %d over %d samples)", int(history[0]), int(value), len(history)))
	}
	if severity == "" {
		return clearRule()
	}
	return activeRule(AlertCondition{
		Key:        hostKey,
		Severity:   severity,
		Message:    "TCP: " + strings.Join(reasons, "; ") + ".",
		MetricName: "tcp_connections",
		Value:      value,
		Threshold:  boundary,
		Details:    mergeDetails(map[string]interface{}{"growth": growing, "window_samples": len(history)}, metricEvidenceDetails(snap.Metrics.ConnectionsState, snap.Metrics, "count")),
	})
}

// SustainedConnectionGrowth detects a monotone-enough climb. Strict
// monotonicity would be defeated by one sample of jitter, so the series must
// rise across the window to at least tcpGrowthFactor times its opening value,
// end at or near its own peak (not recovering from a spike), and never give
// back more than half of the rise in a single step.
func SustainedConnectionGrowth(values []float64) bool {
	return sustainedConnectionGrowth(values, tcpGrowthFloor, tcpGrowthMinSamples, tcpGrowthFactor)
}

func sustainedConnectionGrowth(values []float64, floor, minSamples int, factor float64) bool {
	if len(values) < minSamples {
		return false
	}
	first, last := values[0], values[len(values)-1]
	if last < float64(floor) {
		return false
	}
	if first <= 0 || last < first*factor {
		return false
	}
	peak := 0.0
	deepestDrop := 0.0
	for i, value := range values {
		if value > peak {
			peak = value
		}
		if i > 0 && values[i-1]-value > deepestDrop {
			deepestDrop = values[i-1] - value
		}
	}
	if last < peak*0.9 {
		return false
	}
	return deepestDrop <= (last-first)*0.5
}

type gpuUsageRule struct{}

func (gpuUsageRule) ID() string { return RuleGPUUsage }

func (gpuUsageRule) Evaluate(_ context.Context, snap AlertSnapshot) RuleEvaluation {
	if snap.Metrics == nil {
		return failedRule("no metrics snapshot")
	}
	state := snap.Metrics.GPUState
	if state.Status == "" && snap.Metrics.GPUUsage == nil {
		return unsupportedRule("no GPU usage is reported on this host")
	}
	legacy := float64(0)
	if snap.Metrics.GPUUsage != nil {
		legacy = *snap.Metrics.GPUUsage
	}
	value, refused, ok := ruleMetricValue(state, legacy, snap, "percent", 0, 100)
	if !ok {
		return refused
	}
	warning := snap.Settings.GPUUsageWarningPercent
	if warning <= 0 || warning > 100 {
		warning = GPUUsageWarning
	}
	return evaluateUsagePercent(warning, 0, AlertCondition{
		Key: hostKey, Message: fmt.Sprintf("GPU usage is %.1f%%.", value), MetricName: "gpu_usage_percent", Value: value,
		Details: metricEvidenceDetails(state, snap.Metrics, "percent"),
	})
}

// memoryPressureRule alerts on the platform-neutral memory-pressure level:
// elevated -> warning, critical -> critical. An unknown level means no
// supported signal exists, which is reported as unsupported, not healthy.
type memoryPressureRule struct{}

func (memoryPressureRule) ID() string { return RuleMemoryPressure }

func (memoryPressureRule) Evaluate(_ context.Context, snap AlertSnapshot) RuleEvaluation {
	if snap.PressureErr != nil {
		return failedRule(snap.PressureErr.Error())
	}
	reading := snap.MemoryPressure
	if reading == nil {
		return failedRule("no memory-pressure reading")
	}
	if snap.Now.IsZero() || reading.ObservedAt.IsZero() {
		return failedRule("memory-pressure reading is missing its observation time")
	}
	if reading.ObservedAt.After(snap.Now.Add(5 * time.Second)) {
		return failedRule("memory-pressure observation time is implausibly in the future")
	}
	interval := time.Duration(snap.Settings.MetricCollectionInterval) * time.Second
	if interval <= 0 {
		interval = time.Duration(defaultSettings.MetricCollectionInterval) * time.Second
	}
	maxAge := 2 * interval
	if age := snap.Now.Sub(reading.ObservedAt); age > maxAge {
		return failedRule(fmt.Sprintf("memory-pressure reading is stale (%s old; freshness limit %s)", age.Round(time.Second), maxAge))
	}
	if reading.LevelSource == "" || reading.LevelReason == "" {
		return failedRule("memory-pressure reading is missing its source or deciding reason")
	}
	var severity string
	switch reading.Level {
	case collectors.MemoryPressureCritical:
		severity = SeverityCritical
	case collectors.MemoryPressureElevated:
		severity = SeverityWarning
	case collectors.MemoryPressureNormal:
		return clearRule()
	default:
		return unsupportedRule("memory-pressure level is unknown: " + reading.LevelReason)
	}
	signals := map[string]interface{}{}
	signalEvidence := map[string]interface{}{}
	for name, state := range reading.Signals {
		witness := map[string]interface{}{
			"status": state.Status, "reason": state.Reason,
			"provenance": state.Provenance, "units": state.Units,
		}
		if !state.ObservedAt.IsZero() {
			witness["observed_at"] = state.ObservedAt.UTC().Format(time.RFC3339Nano)
		}
		if state.Status == "measured" {
			signals[name] = state.Value
			witness["value"] = state.Value
		}
		signalEvidence[name] = witness
	}
	contributors := make([]interface{}, 0, len(reading.Contributors))
	for _, c := range reading.Contributors {
		contributors = append(contributors, map[string]interface{}{
			"pid": c.PID, "name": c.Name, "owner": c.Owner,
			"major_faults_per_second": c.MajorFaultsPerSecond, "fault_status": c.FaultStatus, "fault_counter": c.FaultCounter,
			"swap_kb": c.SwapKB, "swap_status": c.SwapStatus, "rss_kb": c.RSSKB,
		})
	}
	message := fmt.Sprintf("Memory pressure is %s: %s.", reading.Level, reading.LevelReason)
	if len(reading.Contributors) > 0 {
		top := reading.Contributors[0]
		message += fmt.Sprintf(" Top contributor: %s (pid %d, owner %s).", top.Name, top.PID, top.Owner)
	}
	return activeRule(AlertCondition{
		Key:        hostKey,
		Severity:   severity,
		Message:    message,
		MetricName: "memory_pressure_level",
		Value:      float64(collectors.LevelRank(reading.Level)),
		Details: map[string]interface{}{
			"level":                   reading.Level,
			"level_source":            reading.LevelSource,
			"level_reason":            reading.LevelReason,
			"observation_status":      "measured",
			"observation_provenance":  reading.LevelSource,
			"observation_units":       "level",
			"observation_observed_at": reading.ObservedAt.UTC().Format(time.RFC3339Nano),
			"platform":                reading.Platform,
			"signals":                 signals,
			"signal_evidence":         signalEvidence,
			"contributors":            contributors,
			"contributors_status":     reading.ContributorsStatus,
			"contributors_reason":     reading.ContributorsReason,
		},
	})
}
