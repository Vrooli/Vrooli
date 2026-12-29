package services

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	catalogpkg "github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/investigations"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/memory"
)

// fakeSnapshotSource is the evaluator's metric boundary.
type fakeSnapshotSource struct {
	mu       sync.Mutex
	metrics  *models.MetricsResponse
	pressure *models.MemoryPressure
}

type fakeProcessSnapshotSource struct{ *fakeSnapshotSource }

func (fakeProcessSnapshotSource) GetProcessTimelineRanked(context.Context, time.Duration, string, int, string) ([]repository.ProcessTimelineEntry, error) {
	return nil, nil
}

func TestNewAlertEvaluatorRegistersOwnerProcessRules(t *testing.T) {
	world := newAlertTestWorld(t, time.Time{})
	source := fakeProcessSnapshotSource{fakeSnapshotSource: &fakeSnapshotSource{}}
	evaluator := NewAlertEvaluator(world.settings, source, world.repo, world.alerts, nil)

	got := make(map[string]bool, len(evaluator.rules))
	for _, rule := range evaluator.rules {
		got[rule.ID()] = true
	}
	for _, id := range []string{RuleSustainedProcessCPU, RuleGPUCapableWorkOnCPU, RuleOwnerActionAge} {
		if !got[id] {
			t.Errorf("default evaluator rules do not include %q", id)
		}
	}
}

func TestAlertEvaluatorEvaluationIntervalTracksLiveSettings(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	if got := h.eval.EvaluationInterval(); got != 20*time.Second {
		t.Fatalf("default evaluation interval = %s, want 20s", got)
	}
	settings := h.settings.GetSettings()
	settings.ThresholdCheckInterval = 45
	if err := h.settings.UpdateSettings(settings); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if got := h.eval.EvaluationInterval(); got != 45*time.Second {
		t.Fatalf("configured evaluation interval = %s, want 45s", got)
	}
}

func (f *fakeSnapshotSource) GetCurrentMetricsFresh(context.Context) (*models.MetricsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.metrics == nil {
		return nil, nil
	}
	copied := *f.metrics
	return &copied, nil
}

func (f *fakeSnapshotSource) GetMemoryPressure(context.Context) (*models.MemoryPressure, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pressure, nil
}

func (f *fakeSnapshotSource) setCPU(percent float64, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.metrics = &models.MetricsResponse{Timestamp: at, CPUUsage: percent, CPUState: models.MetricState{Status: "measured", Value: percent, Units: "percent", Provenance: "fixture/cpu", ObservedAt: at, CycleID: "fixture-cycle"}}
}

func (f *fakeSnapshotSource) setPressure(level string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pressure = &models.MemoryPressure{Level: level, LevelSource: "test", LevelReason: "fixture says " + level, Platform: "linux"}
}

type fakeEscalator struct {
	mu    sync.Mutex
	calls []*models.Alert
}

func (f *fakeEscalator) Escalate(_ context.Context, alert *models.Alert) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, alert)
	return "anomaly-test-1", nil
}

func (f *fakeEscalator) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type evaluatorHarness struct {
	eval      *AlertEvaluator
	source    *fakeSnapshotSource
	repo      *memory.MemoryRepository
	clock     *StubClock
	alerts    *AlertService
	escalator *fakeEscalator
	settings  *SettingsManager
}

func newEvaluatorHarness(t *testing.T, rules ...AlertRule) *evaluatorHarness {
	t.Helper()
	world := newAlertTestWorld(t, time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC))
	next := world.settings.GetSettings()
	next.Active = true
	next.AlertSustainSeconds = 300
	if err := world.settings.UpdateSettings(next); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	source := &fakeSnapshotSource{}
	escalator := &fakeEscalator{}
	opts := []AlertEvaluatorOption{WithAlertEvaluatorClock(world.clock), WithAlertEscalator(escalator)}
	if len(rules) > 0 {
		opts = append(opts, WithAlertRules(rules...))
	}
	return &evaluatorHarness{
		eval:      NewAlertEvaluator(world.settings, source, world.repo, world.alerts, nil, opts...),
		source:    source,
		repo:      world.repo,
		clock:     world.clock,
		alerts:    world.alerts,
		escalator: escalator,
		settings:  world.settings,
	}
}

func TestAlertEvaluatorStopContextAndIdempotentStart(t *testing.T) {
	h := newEvaluatorHarness(t)
	h.eval.Start()
	h.eval.Start() // A duplicate start must not create a second loop.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := h.eval.StopContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("StopContext error = %v, want canceled context", err)
	}
	if err := h.eval.StopContext(context.Background()); err != nil {
		t.Fatalf("join evaluator after canceled wait: %v", err)
	}
	h.eval.Start()
	if err := h.eval.StopContext(context.Background()); err != nil {
		t.Fatalf("stop restarted evaluator: %v", err)
	}
}

// pass advances through regular evaluation ticks, keeping the metric
// snapshot fresh so the snapshot rule stays clear.
func (h *evaluatorHarness) pass(t *testing.T, advance time.Duration) {
	t.Helper()
	for interval := h.eval.EvaluationInterval(); advance > interval; advance -= interval {
		h.tick(interval)
	}
	h.tick(advance)
}

func (h *evaluatorHarness) tick(advance time.Duration) {
	h.clock.Advance(advance)
	h.source.mu.Lock()
	if h.source.metrics != nil {
		now := h.clock.Now()
		h.source.metrics.Timestamp = now
		if h.source.metrics.CPUState.Status == "measured" {
			h.source.metrics.CPUState.ObservedAt = now
		}
	}
	if h.source.pressure != nil {
		now := h.clock.Now()
		h.source.pressure.ObservedAt = now
		for name, state := range h.source.pressure.Signals {
			state.ObservedAt = now
			h.source.pressure.Signals[name] = state
		}
	}
	h.source.mu.Unlock()
	h.eval.RunOnce(context.Background())
}

func (h *evaluatorHarness) open(t *testing.T, ruleID string) []*models.Alert {
	t.Helper()
	all, err := h.repo.ListAlerts(context.Background(), repository.AlertFilter{Type: ConditionAlertType, Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	var out []*models.Alert
	for _, alert := range all {
		if alert.Details["rule_id"] == ruleID {
			out = append(out, alert)
		}
	}
	return out
}

func TestAlertEvaluator_OpensOnlyAfterConditionIsSustained(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	h.source.setCPU(90, h.clock.Now()) // >= 85 threshold, < 95: warning

	h.pass(t, 0)
	if got := h.open(t, RuleCPUUsage); len(got) != 0 {
		t.Fatalf("alert opened on first observation: %+v", got[0])
	}
	status := h.eval.RuleStatuses()[0]
	if !status.ConditionActive || !status.PendingSince.Equal(h.clock.Now()) {
		t.Fatalf("rule status = %+v, want an active pending condition", status)
	}

	h.pass(t, 4*time.Minute+59*time.Second)
	if got := h.open(t, RuleCPUUsage); len(got) != 0 {
		t.Fatal("alert opened before the sustain duration elapsed")
	}

	h.pass(t, time.Second)
	opened := h.open(t, RuleCPUUsage)
	if len(opened) != 1 {
		t.Fatalf("open alerts = %d after 5 minutes, want 1", len(opened))
	}
	if opened[0].Severity != SeverityWarning || opened[0].Type != ConditionAlertType || opened[0].MetricValue != 90 {
		t.Fatalf("opened alert = %+v", opened[0])
	}
	if opened[0].Details["lifecycle_phase"] != "open_warning" {
		t.Fatalf("lifecycle phase = %v, want open_warning", opened[0].Details["lifecycle_phase"])
	}
	if opened[0].Details["observation_status"] != "measured" || opened[0].Details["observation_units"] != "percent" || opened[0].Details["observation_provenance"] != "fixture/cpu" || opened[0].Details["observation_cycle_id"] != "fixture-cycle" || opened[0].Details["observation_observed_at"] != h.clock.Now().UTC().Format(time.RFC3339Nano) {
		t.Fatalf("persisted alert omitted its metric observation witness: %#v", opened[0].Details)
	}

	for i := 0; i < 5; i++ {
		h.pass(t, 20*time.Second)
	}
	if got := h.open(t, RuleCPUUsage); len(got) != 1 {
		t.Fatalf("open alerts = %d after repeated passes, want exactly 1 (dedup)", len(got))
	}
}

func TestAlertEvaluator_BriefSpikeNeverAlerts(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	h.source.setCPU(99, h.clock.Now())
	h.pass(t, 0)
	h.pass(t, 2*time.Minute)
	h.source.setCPU(20, h.clock.Now())
	h.pass(t, 20*time.Second)
	h.source.setCPU(99, h.clock.Now())
	h.pass(t, 20*time.Second)
	h.pass(t, 4*time.Minute)
	if got := h.open(t, RuleCPUUsage); len(got) != 0 {
		t.Fatal("an interrupted condition opened an alert; the sustain window must restart")
	}
}

func TestAlertEvaluator_CriticalNeedsItsOwnSustainAndEscalatesOnce(t *testing.T) {
	h := newEvaluatorHarness(t, memoryPressureRule{})
	h.source.setPressure(collectors.MemoryPressureElevated)
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)
	opened := h.open(t, RuleMemoryPressure)
	if len(opened) != 1 || opened[0].Severity != SeverityWarning {
		t.Fatalf("open = %+v, want one warning", opened)
	}

	h.source.setPressure(collectors.MemoryPressureCritical)
	h.pass(t, 20*time.Second)
	h.pass(t, 4*time.Minute)
	if got := h.open(t, RuleMemoryPressure); got[0].Severity != SeverityWarning {
		t.Fatalf("severity = %s before critical was sustained, want warning", got[0].Severity)
	}
	if h.escalator.count() != 0 {
		t.Fatal("escalated before critical was sustained")
	}

	// Critical was first observed at the 20 s pass; 4 m + 1 m later it has
	// held for exactly the sustain duration.
	h.pass(t, time.Minute)
	got := h.open(t, RuleMemoryPressure)
	if len(got) != 1 || got[0].Severity != SeverityCritical {
		t.Fatalf("open = %+v, want the same alert upgraded to critical", got)
	}
	if got[0].ID != opened[0].ID {
		t.Fatalf("critical opened a second alert %s instead of upgrading %s", got[0].ID, opened[0].ID)
	}
	if h.escalator.count() != 1 {
		t.Fatalf("escalations = %d, want 1", h.escalator.count())
	}
	if got[0].Details["escalated"] != true || got[0].Details["anomaly_id"] != "anomaly-test-1" {
		t.Fatalf("escalation not recorded on the alert: %+v", got[0].Details)
	}
	if got[0].Details["lifecycle_phase"] != "open_critical" {
		t.Fatalf("lifecycle phase = %v, want open_critical", got[0].Details["lifecycle_phase"])
	}

	for i := 0; i < 10; i++ {
		h.pass(t, time.Minute)
	}
	if h.escalator.count() != 1 {
		t.Fatalf("escalations = %d after the condition persisted, want exactly 1", h.escalator.count())
	}
}

func TestAlertEvaluator_AutoInvestigationPolicyControlsCriticalEscalation(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	settings := h.settings.GetSettings()
	settings.AutoInvestigateCriticalRules[RuleCPUUsage] = false
	if err := h.settings.UpdateSettings(settings); err != nil {
		t.Fatalf("disable CPU investigation: %v", err)
	}
	h.source.setCPU(99, h.clock.Now())
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)
	if alerts := h.open(t, RuleCPUUsage); len(alerts) != 1 || alerts[0].Severity != SeverityCritical {
		t.Fatalf("critical alert = %+v, want one critical alert", alerts)
	}
	if got := h.escalator.count(); got != 0 {
		t.Fatalf("escalations with policy disabled = %d, want 0", got)
	}

	settings = h.settings.GetSettings()
	settings.AutoInvestigateCriticalRules[RuleCPUUsage] = true
	if err := h.settings.UpdateSettings(settings); err != nil {
		t.Fatalf("enable CPU investigation: %v", err)
	}
	h.pass(t, 20*time.Second)
	if got := h.escalator.count(); got != 1 {
		t.Fatalf("escalations after enabling policy = %d, want 1", got)
	}
}

func TestAlertEvaluator_ResolvesOnlyAfterClearIsSustained(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	h.source.setCPU(90, h.clock.Now())
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)
	opened := h.open(t, RuleCPUUsage)
	if len(opened) != 1 {
		t.Fatal("setup: alert did not open")
	}

	h.source.setCPU(10, h.clock.Now())
	h.pass(t, 20*time.Second)
	h.pass(t, 3*time.Minute)
	// A relapse inside the clear window restarts it.
	h.source.setCPU(90, h.clock.Now())
	h.pass(t, 20*time.Second)
	h.source.setCPU(10, h.clock.Now())
	h.pass(t, 20*time.Second)
	h.pass(t, 4*time.Minute+30*time.Second)
	if got := h.open(t, RuleCPUUsage); len(got) != 1 {
		t.Fatal("alert resolved before the condition stayed clear for the sustain duration")
	}

	h.pass(t, 30*time.Second)
	if got := h.open(t, RuleCPUUsage); len(got) != 0 {
		t.Fatalf("alert still open after 5 minutes clear: %+v", got[0])
	}
	resolved, err := h.repo.GetAlert(context.Background(), opened[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.ResolvedAt == nil || !resolved.ResolvedAt.Equal(h.clock.Now()) {
		t.Fatalf("ResolvedAt = %v, want the evaluator clock time %v", resolved.ResolvedAt, h.clock.Now())
	}
	if resolved.Details["lifecycle_phase"] != "resolved" {
		t.Fatalf("lifecycle phase = %v, want resolved", resolved.Details["lifecycle_phase"])
	}
}

func TestAlertEvaluatorMissingMetricSourceCannotResolveActiveAlert(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	h.source.setCPU(90, h.clock.Now())
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)
	opened := h.open(t, RuleCPUUsage)
	if len(opened) != 1 {
		t.Fatal("setup: CPU alert did not open")
	}

	h.source.mu.Lock()
	h.source.metrics.CPUState.Value = 10
	h.source.metrics.CPUState.Provenance = ""
	h.source.metrics.Timestamp = h.clock.Now()
	h.source.metrics.CPUState.ObservedAt = h.clock.Now()
	h.source.mu.Unlock()
	h.pass(t, 6*time.Minute)

	if got := h.open(t, RuleCPUUsage); len(got) != 1 || got[0].ID != opened[0].ID {
		t.Fatalf("source-less low reading resolved or replaced active alert: %+v", got)
	}
	for _, status := range h.eval.RuleStatuses() {
		if status.RuleID == RuleCPUUsage && status.Status != RuleFailed {
			t.Fatalf("source-less low reading status = %q, want failed/unknown", status.Status)
		}
	}
}

func TestAlertEvaluator_UnsupportedRuleNeitherOpensNorResolves(t *testing.T) {
	h := newEvaluatorHarness(t, memoryPressureRule{})
	h.source.setPressure(collectors.MemoryPressureElevated)
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)
	if len(h.open(t, RuleMemoryPressure)) != 1 {
		t.Fatal("setup: alert did not open")
	}

	h.source.setPressure(collectors.MemoryPressureUnknown)
	for i := 0; i < 20; i++ {
		h.pass(t, time.Minute)
	}
	if got := h.open(t, RuleMemoryPressure); len(got) != 1 {
		t.Fatal("an unknown level resolved the alert; absence of evidence is not a clear condition")
	}
	status := h.eval.RuleStatuses()[0]
	if status.Status != RuleUnsupported || !strings.Contains(status.Reason, "unknown") {
		t.Fatalf("rule status = %+v, want unsupported naming the unknown level", status)
	}
}

func TestAlertEvaluator_StaleNormalMemoryPressureCannotResolveActiveAlert(t *testing.T) {
	h := newEvaluatorHarness(t, memoryPressureRule{})
	h.source.setPressure(collectors.MemoryPressureCritical)
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)
	opened := h.open(t, RuleMemoryPressure)
	if len(opened) != 1 {
		t.Fatal("setup: pressure alert did not open")
	}

	h.source.mu.Lock()
	h.source.pressure.Level = collectors.MemoryPressureNormal
	h.source.pressure.LevelReason = "signals below boundaries"
	h.source.mu.Unlock()
	h.clock.Advance(41 * time.Second) // Beyond twice the 20-second collection interval.
	h.eval.RunOnce(context.Background())

	if got := h.open(t, RuleMemoryPressure); len(got) != 1 {
		t.Fatal("stale normal pressure evidence resolved an active alert")
	}
	for _, status := range h.eval.RuleStatuses() {
		if status.RuleID == RuleMemoryPressure && status.Status != RuleFailed {
			t.Fatalf("stale normal reading status = %q, want failed/unknown", status.Status)
		}
	}
}

func TestAlertEvaluator_MemoryPressureRecoveryRequiresFreshSustainedNormal(t *testing.T) {
	h := newEvaluatorHarness(t, memoryPressureRule{})
	h.source.setPressure(collectors.MemoryPressureCritical)
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)
	opened := h.open(t, RuleMemoryPressure)
	if len(opened) != 1 {
		t.Fatal("setup: pressure alert did not open")
	}

	// Losing the collector is not evidence of recovery, even when it persists.
	h.source.setPressure(collectors.MemoryPressureUnknown)
	for i := 0; i < 8; i++ {
		h.pass(t, time.Minute)
	}
	if got := h.open(t, RuleMemoryPressure); len(got) != 1 || got[0].ID != opened[0].ID {
		t.Fatalf("collector loss changed the active alert: %+v", got)
	}

	// Fresh normal observations begin the recovery window; a relapse resets it.
	h.source.setPressure(collectors.MemoryPressureNormal)
	h.pass(t, 0)
	h.pass(t, 3*time.Minute)
	h.source.setPressure(collectors.MemoryPressureCritical)
	h.pass(t, 20*time.Second)
	if got := h.open(t, RuleMemoryPressure); len(got) != 1 {
		t.Fatal("pressure alert resolved before recovery was sustained")
	}

	h.source.setPressure(collectors.MemoryPressureNormal)
	h.pass(t, 0)
	h.pass(t, 4*time.Minute+59*time.Second)
	if got := h.open(t, RuleMemoryPressure); len(got) != 1 {
		t.Fatal("pressure alert resolved before the clear window elapsed")
	}
	h.pass(t, time.Second)
	if got := h.open(t, RuleMemoryPressure); len(got) != 0 {
		t.Fatalf("fresh sustained recovery left pressure alert open: %+v", got)
	}

	resolved, err := h.repo.GetAlert(context.Background(), opened[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.ResolvedAt == nil || !resolved.ResolvedAt.Equal(h.clock.Now()) {
		t.Fatalf("resolved alert timestamp = %v, want %v", resolved.ResolvedAt, h.clock.Now())
	}
}

func TestAlertEvaluator_AdoptsOpenAlertsAcrossRestart(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	h.source.setCPU(90, h.clock.Now())
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)
	if len(h.open(t, RuleCPUUsage)) != 1 {
		t.Fatal("setup: alert did not open")
	}

	restarted := NewAlertEvaluator(h.settings, h.source, h.repo, h.alerts, nil,
		WithAlertEvaluatorClock(h.clock), WithAlertRules(cpuUsageRule{}))
	h.eval = restarted
	h.pass(t, 20*time.Second)
	h.pass(t, 6*time.Minute)
	if got := h.open(t, RuleCPUUsage); len(got) != 1 {
		t.Fatalf("open alerts after restart = %d, want the adopted one only", len(got))
	}

	h.source.setCPU(10, h.clock.Now())
	h.pass(t, 20*time.Second)
	h.pass(t, 5*time.Minute)
	if got := h.open(t, RuleCPUUsage); len(got) != 0 {
		t.Fatal("restarted evaluator did not resolve the adopted alert")
	}
}

func TestAlertEvaluator_InactiveMonitoringEvaluatesNothing(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	if err := h.settings.SetActive(false); err != nil {
		t.Fatal(err)
	}
	h.source.setCPU(99, h.clock.Now())
	h.pass(t, 0)
	h.pass(t, 10*time.Minute)
	if got := h.open(t, RuleCPUUsage); len(got) != 0 {
		t.Fatal("a paused monitor opened an alert")
	}
	if !h.eval.EvaluatedAt().IsZero() {
		t.Fatal("a paused monitor recorded an evaluation pass")
	}
}

func TestAlertEvaluator_ListAlertsSeparatesEventsFromConditions(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	if err := h.alerts.SendThresholdViolation(context.Background(), &models.ThresholdViolation{MetricName: "disk_used_percent", CurrentValue: 91, Severity: "high", Timestamp: h.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	h.source.setCPU(90, h.clock.Now())
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)

	active, err := h.eval.ListAlerts(context.Background(), AlertQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].Type != ConditionAlertType {
		t.Fatalf("default listing = %d alerts, want only the open condition", len(active))
	}
	all, err := h.eval.ListAlerts(context.Background(), AlertQuery{Status: "all", IncludeEvents: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("listing with events = %d, want 2", len(all))
	}
	if _, err := h.eval.ListAlerts(context.Background(), AlertQuery{Status: "bogus"}); err == nil {
		t.Fatal("unknown status was accepted")
	}
}

func TestPortedHostRules(t *testing.T) {
	settings := defaultSettings
	gpu := func(v float64) *float64 { return &v }
	now := time.Unix(1000, 0)
	percent := func(v float64) models.MetricState {
		return models.MetricState{Status: "measured", Value: v, Units: "percent", Provenance: "fixture/metric", ObservedAt: now}
	}
	count := func(v float64) models.MetricState {
		return models.MetricState{Status: "measured", Value: v, Units: "count", Provenance: "fixture/network", ObservedAt: now}
	}
	cases := []struct {
		name     string
		rule     AlertRule
		metrics  *models.MetricsResponse
		status   string
		severity string // "" = clear
	}{
		{"cpu below threshold", cpuUsageRule{}, &models.MetricsResponse{CPUState: percent(84.9)}, RuleSupported, ""},
		{"cpu at threshold", cpuUsageRule{}, &models.MetricsResponse{CPUState: percent(85)}, RuleSupported, SeverityWarning},
		{"cpu below configured critical", cpuUsageRule{}, &models.MetricsResponse{CPUState: percent(95)}, RuleSupported, SeverityWarning},
		{"cpu at configured critical", cpuUsageRule{}, &models.MetricsResponse{CPUState: percent(97)}, RuleSupported, SeverityCritical},
		{"cpu legacy scalar lacks evidence", cpuUsageRule{}, &models.MetricsResponse{Timestamp: now, CPUUsage: 96}, RuleFailed, ""},
		{"cpu unsupported", cpuUsageRule{}, &models.MetricsResponse{CPUState: models.MetricState{Status: "unsupported", Reason: "no backend"}}, RuleUnsupported, ""},
		{"cpu stale", cpuUsageRule{}, &models.MetricsResponse{CPUState: models.MetricState{Status: "stale", Reason: "old"}}, RuleFailed, ""},
		{"memory at threshold", memoryUsageRule{}, &models.MetricsResponse{MemoryState: percent(90)}, RuleSupported, SeverityWarning},
		{"memory at threshold+5", memoryUsageRule{}, &models.MetricsResponse{MemoryState: percent(95)}, RuleSupported, SeverityCritical},
		{"memory healthy while thrashing", memoryUsageRule{}, &models.MetricsResponse{MemoryState: percent(53)}, RuleSupported, ""},
		{"tcp normal busy host", &tcpConnectionsRule{}, &models.MetricsResponse{ConnectionsState: count(650)}, RuleSupported, ""},
		{"tcp at warning level", &tcpConnectionsRule{}, &models.MetricsResponse{ConnectionsState: count(5000)}, RuleSupported, SeverityWarning},
		{"tcp at critical level", &tcpConnectionsRule{}, &models.MetricsResponse{ConnectionsState: count(20000)}, RuleSupported, SeverityCritical},
		{"tcp leak incident level", &tcpConnectionsRule{}, &models.MetricsResponse{ConnectionsState: count(57706)}, RuleSupported, SeverityCritical},
		{"tcp unread", &tcpConnectionsRule{}, &models.MetricsResponse{ConnectionsState: models.MetricState{Status: "unsupported", Reason: "no backend"}}, RuleUnsupported, ""},
		{"gpu at 90", gpuUsageRule{}, &models.MetricsResponse{GPUState: percent(90)}, RuleSupported, SeverityWarning},
		{"gpu legacy scalar lacks evidence", gpuUsageRule{}, &models.MetricsResponse{Timestamp: now, GPUUsage: gpu(91)}, RuleFailed, ""},
		{"gpu absent", gpuUsageRule{}, &models.MetricsResponse{}, RuleUnsupported, ""},
		{"snapshot missing", metricsSnapshotRule{}, nil, RuleSupported, SeverityCritical},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eval := tc.rule.Evaluate(context.Background(), AlertSnapshot{Now: now, Settings: settings, Metrics: tc.metrics})
			if eval.Status != tc.status {
				t.Fatalf("status = %s (%s), want %s", eval.Status, eval.Reason, tc.status)
			}
			switch {
			case tc.severity == "" && len(eval.Conditions) != 0:
				t.Fatalf("conditions = %+v, want clear", eval.Conditions)
			case tc.severity != "" && (len(eval.Conditions) != 1 || eval.Conditions[0].Severity != tc.severity):
				t.Fatalf("conditions = %+v, want one %s", eval.Conditions, tc.severity)
			}
		})
	}
}

func TestAlertRulesUseConfiguredBoundaries(t *testing.T) {
	settings := defaultSettings
	settings.CPUThreshold, settings.CPUCriticalPercent = 70, 82
	settings.MemoryThreshold, settings.MemoryCriticalPercent = 60, 72
	settings.TCPConnectionsWarning, settings.TCPConnectionsCritical = 100, 250
	settings.GPUUsageWarningPercent = 40
	now := time.Unix(1000, 0)
	percent := func(value float64) models.MetricState {
		return models.MetricState{Status: "measured", Value: value, Units: "percent", Provenance: "fixture/metric", ObservedAt: now}
	}
	count := func(value float64) models.MetricState {
		return models.MetricState{Status: "measured", Value: value, Units: "count", Provenance: "fixture/network", ObservedAt: now}
	}
	cases := []struct {
		name    string
		rule    AlertRule
		metrics *models.MetricsResponse
		want    string
	}{
		{"cpu critical", cpuUsageRule{}, &models.MetricsResponse{CPUState: percent(82)}, SeverityCritical},
		{"memory critical", memoryUsageRule{}, &models.MetricsResponse{MemoryState: percent(72)}, SeverityCritical},
		{"tcp critical", &tcpConnectionsRule{}, &models.MetricsResponse{ConnectionsState: count(250)}, SeverityCritical},
		{"gpu warning", gpuUsageRule{}, &models.MetricsResponse{GPUState: percent(40)}, SeverityWarning},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.rule.Evaluate(context.Background(), AlertSnapshot{Now: now, Settings: settings, Metrics: tc.metrics})
			if len(got.Conditions) != 1 || got.Conditions[0].Severity != tc.want {
				t.Fatalf("conditions = %+v, want severity %s", got.Conditions, tc.want)
			}
		})
	}
}

func TestAlertMetricRulesRejectInvalidOrStaleMeasurements(t *testing.T) {
	now := time.Unix(1000, 0)
	settings := defaultSettings
	base := models.MetricState{Status: "measured", Value: 95, Units: "percent", Provenance: "fixture/cpu", CycleID: "cycle-1", ObservedAt: now}
	cases := []struct {
		name   string
		mutate func(*models.MetricState)
	}{
		{name: "missing observation time", mutate: func(s *models.MetricState) { s.ObservedAt = time.Time{} }},
		{name: "missing source provenance", mutate: func(s *models.MetricState) { s.Provenance = "" }},
		{name: "stale observation", mutate: func(s *models.MetricState) { s.ObservedAt = now.Add(-41 * time.Second) }},
		{name: "future observation", mutate: func(s *models.MetricState) { s.ObservedAt = now.Add(time.Nanosecond) }},
		{name: "non-finite value", mutate: func(s *models.MetricState) { s.Value = math.NaN() }},
		{name: "out-of-range percent", mutate: func(s *models.MetricState) { s.Value = 101 }},
		{name: "wrong unit", mutate: func(s *models.MetricState) { s.Units = "bytes" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := base
			tc.mutate(&state)
			got := cpuUsageRule{}.Evaluate(context.Background(), AlertSnapshot{Now: now, Settings: settings, Metrics: &models.MetricsResponse{CPUState: state}})
			if got.Status != RuleFailed || len(got.Conditions) != 0 {
				t.Fatalf("evaluation = %+v, want failed with no healthy/alert condition", got)
			}
		})
	}
}

func TestAlertConditionCarriesMetricObservationWitness(t *testing.T) {
	now := time.Unix(1000, 0)
	state := models.MetricState{Status: "measured", Value: 95, Units: "percent", Provenance: "native/proc-stat", CycleID: "cpu-cycle-7", ObservedAt: now}
	got := cpuUsageRule{}.Evaluate(context.Background(), AlertSnapshot{Now: now, Settings: defaultSettings, Metrics: &models.MetricsResponse{CPUState: state}})
	if len(got.Conditions) != 1 {
		t.Fatalf("conditions = %+v, want CPU alert", got.Conditions)
	}
	details := got.Conditions[0].Details
	if details["observation_status"] != "measured" || details["observation_units"] != "percent" || details["observation_provenance"] != "native/proc-stat" || details["observation_cycle_id"] != "cpu-cycle-7" || details["observation_observed_at"] != now.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("condition evidence = %#v, want complete observation witness", details)
	}
}

func TestMetricsSnapshotRule_FrozenSnapshotIsCritical(t *testing.T) {
	now := time.Unix(10_000, 0)
	settings := defaultSettings // 20 s collection interval
	fresh := metricsSnapshotRule{}.Evaluate(context.Background(), AlertSnapshot{Now: now, Settings: settings, Metrics: &models.MetricsResponse{Timestamp: now.Add(-199 * time.Second)}})
	if len(fresh.Conditions) != 0 {
		t.Fatal("a snapshot younger than ten intervals raised an alert")
	}
	frozen := metricsSnapshotRule{}.Evaluate(context.Background(), AlertSnapshot{Now: now, Settings: settings, Metrics: &models.MetricsResponse{Timestamp: now.Add(-201 * time.Second)}})
	if len(frozen.Conditions) != 1 || frozen.Conditions[0].Severity != SeverityCritical {
		t.Fatalf("frozen snapshot = %+v, want critical", frozen)
	}
}

func TestMetricsSnapshotRuleDoesNotClearOnMissingOrFutureTimestamp(t *testing.T) {
	now := time.Unix(10_000, 0)
	for _, tc := range []struct {
		name string
		at   time.Time
	}{
		{"missing timestamp", time.Time{}},
		{"future timestamp", now.Add(6 * time.Second)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eval := metricsSnapshotRule{}.Evaluate(context.Background(), AlertSnapshot{
				Now: now, Settings: defaultSettings, Metrics: &models.MetricsResponse{Timestamp: tc.at},
			})
			if len(eval.Conditions) != 1 || eval.Conditions[0].MetricName != RuleMetricsSnapshot {
				t.Fatalf("evaluation = %+v, want active collection-health condition", eval)
			}
		})
	}
}

func TestAlertEvaluatorDoesNotResolveOpenSnapshotAlertWhenTimestampDisappears(t *testing.T) {
	h := newEvaluatorHarness(t, metricsSnapshotRule{})
	start := h.clock.Now()
	h.source.mu.Lock()
	h.source.metrics = &models.MetricsResponse{Timestamp: start.Add(-5 * time.Minute)}
	h.source.mu.Unlock()
	h.eval.RunOnce(context.Background())
	for elapsed := time.Duration(0); elapsed < 5*time.Minute; elapsed += 20 * time.Second {
		h.clock.Advance(20 * time.Second)
		h.eval.RunOnce(context.Background())
	}
	if got := h.open(t, RuleMetricsSnapshot); len(got) != 1 {
		t.Fatalf("stale snapshot alerts = %d, want one open alert", len(got))
	}

	h.source.mu.Lock()
	h.source.metrics.Timestamp = time.Time{}
	h.source.mu.Unlock()
	h.clock.Advance(20 * time.Second)
	h.eval.RunOnce(context.Background())
	if got := h.open(t, RuleMetricsSnapshot); len(got) != 1 {
		t.Fatalf("missing timestamp resolved the existing collection-loss alert: %+v", got)
	}
}

func TestMemoryPressureRule_CarriesContributorsAndSignals(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	reading := &models.MemoryPressure{
		Level: collectors.MemoryPressureCritical, LevelSource: "linux psi + swap-in rate", LevelReason: "memory PSI full avg60 19.77% >= 5.00%", Platform: "linux",
		ObservedAt: now,
		Signals: map[string]models.MetricState{
			collectors.SignalPSIFullAvg60:       {Status: "measured", Value: 19.77, Provenance: "linux/proc/pressure/memory", Units: "percent", ObservedAt: now},
			collectors.SignalPageReadsPerSecond: {Status: "unsupported", Reason: "Windows counter", Provenance: "unsupported/windows", Units: "pages per second", ObservedAt: now},
		},
		Contributors:       []models.MemoryPressureContributor{{PID: 4242, Name: "node", Owner: "agent-manager", MajorFaultsPerSecond: 3100, FaultStatus: "measured", SwapKB: 6_000_000, SwapStatus: "measured"}},
		ContributorsStatus: "measured",
	}
	eval := memoryPressureRule{}.Evaluate(context.Background(), AlertSnapshot{Now: now, Settings: defaultSettings, MemoryPressure: reading})
	if len(eval.Conditions) != 1 || eval.Conditions[0].Severity != SeverityCritical {
		t.Fatalf("evaluation = %+v, want one critical condition", eval)
	}
	condition := eval.Conditions[0]
	if condition.Details["observation_status"] != "measured" || condition.Details["observation_provenance"] != reading.LevelSource || condition.Details["observation_units"] != "level" || condition.Details["observation_observed_at"] != now.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("pressure alert lacks reportable observation witness: %+v", condition.Details)
	}
	if !strings.Contains(condition.Message, "node (pid 4242, owner agent-manager)") {
		t.Fatalf("message %q does not name the top contributor", condition.Message)
	}
	signals := condition.Details["signals"].(map[string]interface{})
	if signals[collectors.SignalPSIFullAvg60] != 19.77 {
		t.Fatalf("signals = %v, want the measured PSI value", signals)
	}
	if _, leaked := signals[collectors.SignalPageReadsPerSecond]; leaked {
		t.Fatal("an unsupported signal was copied into alert evidence as a value")
	}
	signalEvidence := condition.Details["signal_evidence"].(map[string]interface{})
	psi := signalEvidence[collectors.SignalPSIFullAvg60].(map[string]interface{})
	if psi["status"] != "measured" || psi["value"] != 19.77 || psi["provenance"] != "linux/proc/pressure/memory" || psi["units"] != "percent" || psi["observed_at"] != now.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("measured pressure signal witness = %+v", psi)
	}
	pending := signalEvidence[collectors.SignalPageReadsPerSecond].(map[string]interface{})
	if pending["status"] != "unsupported" || pending["reason"] != "Windows counter" || pending["units"] != "pages per second" {
		t.Fatalf("unavailable pressure signal witness = %+v", pending)
	}
	if _, leaked := pending["value"]; leaked {
		t.Fatalf("non-measured signal leaked a numeric value: %+v", pending)
	}
	if contributors := condition.Details["contributors"].([]interface{}); len(contributors) != 1 {
		t.Fatalf("contributors = %v", contributors)
	}
}

func TestMemoryPressureRuleDoesNotClearOnMissingStaleOrFutureNormalEvidence(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	base := &models.MemoryPressure{Level: collectors.MemoryPressureNormal, LevelSource: "linux psi + swap-in rate", LevelReason: "signals below boundaries", Platform: "linux", ObservedAt: now}
	cases := []struct {
		name   string
		mutate func(*models.MemoryPressure)
	}{
		{name: "missing time", mutate: func(r *models.MemoryPressure) { r.ObservedAt = time.Time{} }},
		{name: "stale", mutate: func(r *models.MemoryPressure) { r.ObservedAt = now.Add(-41 * time.Second) }},
		{name: "future", mutate: func(r *models.MemoryPressure) { r.ObservedAt = now.Add(6 * time.Second) }},
		{name: "missing source", mutate: func(r *models.MemoryPressure) { r.LevelSource = "" }},
		{name: "missing reason", mutate: func(r *models.MemoryPressure) { r.LevelReason = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reading := *base
			tc.mutate(&reading)
			result := memoryPressureRule{}.Evaluate(context.Background(), AlertSnapshot{Now: now, Settings: defaultSettings, MemoryPressure: &reading})
			if result.Status != RuleFailed || len(result.Conditions) != 0 {
				t.Fatalf("evaluation = %+v; invalid normal evidence must be unknown/failed, never clear", result)
			}
		})
	}
}

type countingRunner struct {
	calls  int
	stdout string
}

func (r *countingRunner) Run(_ context.Context, name string, args []string, _ string) (string, string, int, error) {
	r.calls++
	if name != "vrooli" || strings.Join(args, " ") != "agent list --json" {
		return "", "unexpected command", 2, errors.New("exit 2")
	}
	return r.stdout, "", 0, nil
}

func TestCLIAgentInventory_CachesBetweenRefreshes(t *testing.T) {
	runner := &countingRunner{stdout: string(capturedAgentList(t))}
	clock := NewStubClock(time.Unix(0, 0))
	inventory := NewCLIAgentInventory(runner, clock)
	for i := 0; i < 3; i++ {
		got, err := inventory.ListAgentSessions(context.Background())
		if err != nil || len(got.Sessions) != 42 {
			t.Fatalf("ListAgentSessions = %d sessions, %v", len(got.Sessions), err)
		}
		clock.Advance(time.Minute)
	}
	if runner.calls != 1 {
		t.Fatalf("control plane read %d times within 3 minutes, want 1", runner.calls)
	}
	clock.Advance(3 * time.Minute)
	if _, err := inventory.ListAgentSessions(context.Background()); err != nil {
		t.Fatal(err)
	}
	if runner.calls != 2 {
		t.Fatalf("control plane read %d times after the refresh interval, want 2", runner.calls)
	}
}

type recordingRuns struct {
	entryID, anomalyID string
	findings           []catalogpkg.Finding
}

func (r *recordingRuns) ExecuteForAnomaly(_ context.Context, entryID, anomalyID string, findings []catalogpkg.Finding) (ScriptExecution, error) {
	r.entryID, r.anomalyID, r.findings = entryID, anomalyID, findings
	return ScriptExecution{Status: "completed"}, nil
}

func TestAnomalyEscalator_RecordsAnomalyAndTaggedInvestigationRun(t *testing.T) {
	world := newAlertTestWorld(t, time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC))
	runs := &recordingRuns{}
	escalator := NewAnomalyEscalator(world.alerts, runs, world.clock)
	alert := &models.Alert{ID: "cond_memory_pressure_host_1", Message: "Memory pressure is critical", MetricName: "memory_pressure_level", Details: map[string]interface{}{"rule_id": RuleMemoryPressure, "level": "critical"}}

	anomalyID, err := escalator.Escalate(context.Background(), alert)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(anomalyID, "anomaly_memory_pressure_") {
		t.Fatalf("anomaly id = %q", anomalyID)
	}
	if runs.entryID != "memory-pressure" || runs.anomalyID != anomalyID {
		t.Fatalf("investigation run = %s/%s, want memory-pressure tagged with %s", runs.entryID, runs.anomalyID, anomalyID)
	}
	if len(runs.findings) != 1 || runs.findings[0].Code != "sustained_memory_pressure" || runs.findings[0].Severity != SeverityCritical {
		t.Fatalf("findings = %+v", runs.findings)
	}
	events, err := world.repo.ListAlerts(context.Background(), repository.AlertFilter{Type: "anomaly"})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].ResolvedAt == nil || events[0].Details["alert_id"] != alert.ID {
		t.Fatalf("anomaly events = %+v, want one resolved event linked to the alert", events)
	}
}

func TestAlertEvaluatorWarningFollowsAppliedSettings(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	h.source.setCPU(20, h.clock.Now())
	h.pass(t, 0)
	if got := h.eval.RuleStatuses()[0]; got.WarningPercent != 85 || got.ConditionActive {
		t.Fatalf("clear CPU should retain the evaluated boundary: %+v", got)
	}
	settings := h.settings.GetSettings()
	settings.CPUThreshold = 72.5
	if err := h.settings.UpdateSettings(settings); err != nil {
		t.Fatal(err)
	}
	if got := h.eval.RuleStatuses()[0].WarningPercent; got != 85 {
		t.Fatalf("unevaluated settings leaked: %v", got)
	}
	h.source.setCPU(99, h.clock.Now())
	h.pass(t, time.Minute)
	if got := h.eval.RuleStatuses()[0]; got.WarningPercent != 72.5 || !got.ConditionActive {
		t.Fatalf("critical CPU lost its warning boundary: %+v", got)
	}
}

func TestAlertContinuityBreaksAcrossSilenceAndPause(t *testing.T) {
	for _, pause := range []bool{false, true} {
		name := "missing passes"
		if pause {
			name = "paused"
		}
		t.Run(name, func(t *testing.T) {
			h := newEvaluatorHarness(t, cpuUsageRule{})
			breakWindow := func() {
				if pause {
					if err := h.settings.SetActive(false); err != nil {
						t.Fatal(err)
					}
					h.pass(t, 10*time.Second)
					if err := h.settings.SetActive(true); err != nil {
						t.Fatal(err)
					}
				} else {
					h.clock.Advance(6 * time.Minute)
				}
				h.pass(t, 20*time.Second)
			}
			h.source.setCPU(90, h.clock.Now())
			h.pass(t, 0)
			h.pass(t, 280*time.Second)
			breakWindow()
			if len(h.open(t, RuleCPUUsage)) != 0 {
				t.Fatal("silence counted toward opening")
			}
			h.pass(t, 5*time.Minute)
			opened := h.open(t, RuleCPUUsage)
			if len(opened) != 1 {
				t.Fatalf("expected one incident after fresh evidence, got %d", len(opened))
			}
			h.source.setCPU(10, h.clock.Now())
			h.pass(t, 20*time.Second)
			h.pass(t, 280*time.Second)
			breakWindow()
			if active := h.open(t, RuleCPUUsage); len(active) != 1 || active[0].ID != opened[0].ID {
				t.Fatal("silence counted toward recovery")
			}
			since := h.clock.Now()
			h.pass(t, 5*time.Minute)
			closed, err := h.repo.GetAlert(context.Background(), opened[0].ID)
			if err != nil || closed.ResolvedAt == nil || closed.Details["clear_since"] != since.UTC().Format(time.RFC3339Nano) {
				t.Fatalf("missing sustained clearance evidence: %+v err=%v", closed, err)
			}
			h.source.setCPU(90, h.clock.Now())
			h.pass(t, 20*time.Second)
			h.pass(t, 5*time.Minute)
			if next := h.open(t, RuleCPUUsage); len(next) != 1 || next[0].ID == closed.ID {
				t.Fatal("relapse must open a distinct incident")
			}
		})
	}
}

type faultingAlertRepo struct {
	repository.AlertRepository
	failLoad, failResolve bool
}

func (r *faultingAlertRepo) ListAlerts(ctx context.Context, filter repository.AlertFilter) ([]*models.Alert, error) {
	if r.failLoad {
		return nil, errors.New("load failed")
	}
	return r.AlertRepository.ListAlerts(ctx, filter)
}
func (r *faultingAlertRepo) UpdateAlert(ctx context.Context, alert *models.Alert) error {
	if alert.ResolvedAt != nil && r.failResolve {
		return errors.New("write failed")
	}
	return r.AlertRepository.UpdateAlert(ctx, alert)
}
func TestAlertPersistenceFailureDoesNotLoseOpenIdentity(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	repo := &faultingAlertRepo{AlertRepository: h.repo, failLoad: true}
	// Alerts are read by the evaluator and written by the alert service.
	h.eval.repo, h.alerts.repo = repo, repo
	h.source.setCPU(90, h.clock.Now())
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)
	if len(h.open(t, RuleCPUUsage)) != 0 || !h.eval.EvaluatedAt().IsZero() {
		t.Fatal("evaluated without restoring open identities")
	}
	repo.failLoad = false
	h.pass(t, 20*time.Second)
	h.pass(t, 5*time.Minute)
	if len(h.open(t, RuleCPUUsage)) != 1 {
		t.Fatal("missing open incident")
	}
	h.source.setCPU(10, h.clock.Now())
	repo.failResolve = true
	h.pass(t, 20*time.Second)
	h.pass(t, 5*time.Minute)
	if len(h.open(t, RuleCPUUsage)) != 1 {
		t.Fatal("failed write cleared alert")
	}
	repo.failResolve = false
	h.pass(t, 20*time.Second)
	if len(h.open(t, RuleCPUUsage)) != 0 {
		t.Fatal("failed resolution was forgotten")
	}
}

func TestAlertEvaluationGapRequiresNewCriticalWindowButPreservesCriticalIdentity(t *testing.T) {
	h := newEvaluatorHarness(t, cpuUsageRule{})
	h.source.setCPU(90, h.clock.Now())
	h.pass(t, 0)
	h.pass(t, 5*time.Minute)
	opened := h.open(t, RuleCPUUsage)
	if len(opened) != 1 {
		t.Fatal("missing initial warning")
	}
	h.source.setCPU(99, h.clock.Now())
	h.pass(t, 20*time.Second)
	h.pass(t, 4*time.Minute)
	h.clock.Advance(time.Minute)
	h.pass(t, 0)
	if got := h.open(t, RuleCPUUsage); len(got) != 1 || got[0].Severity != SeverityWarning || h.escalator.count() != 0 {
		t.Fatal("escalated across an evidence gap")
	}
	h.pass(t, 5*time.Minute)
	h.clock.Advance(time.Minute)
	h.pass(t, 0)
	if got := h.open(t, RuleCPUUsage); len(got) != 1 || got[0].ID != opened[0].ID || got[0].Severity != SeverityCritical || h.escalator.count() != 1 {
		t.Fatal("gap downgraded or duplicated a still-critical incident")
	}
}
