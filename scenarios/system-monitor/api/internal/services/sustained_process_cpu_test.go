package services

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

type processTimelineFixture struct {
	entries []repository.ProcessTimelineEntry
	err     error
	window  time.Duration
	top     int
	rank    string
}

func (f *processTimelineFixture) GetProcessTimelineRanked(_ context.Context, window time.Duration, _ string, top int, rank string) ([]repository.ProcessTimelineEntry, error) {
	f.window, f.top, f.rank = window, top, rank
	return f.entries, f.err
}

func TestSustainedProcessCPURuleReportsOwnerCommandAndBoundedTimeline(t *testing.T) {
	now := time.Date(2026, 11, 15, 18, 0, 0, 0, time.UTC)
	source := &processTimelineFixture{entries: []repository.ProcessTimelineEntry{{
		Owner: "image-tools", Comm: "sd", PID: 712, CPUPct: 398.4, MaxCPUPct: 425,
		CPUSeconds: 5380, RSSKB: 811000, SampleCount: 39,
		FirstSeen: now.Add(-14 * time.Minute), LastSeen: now.Add(-20 * time.Second),
	}}}
	rule := NewSustainedProcessCPURule(source)
	eval := rule.Evaluate(context.Background(), AlertSnapshot{Now: now})
	if eval.Status != RuleSupported || len(eval.Conditions) != 1 {
		t.Fatalf("evaluation = %+v, want one supported owner condition", eval)
	}
	condition := eval.Conditions[0]
	if condition.Key != "image-tools:sd" || condition.Severity != SeverityCritical || condition.Value != 398.4 {
		t.Fatalf("condition = %+v, want owner+command key and measured CPU", condition)
	}
	if condition.Details["owner"] != "image-tools" || condition.Details["command"] != "sd" || condition.Details["sample_count"] != int64(39) {
		t.Fatalf("condition details = %#v, want owner, command and sample coverage", condition.Details)
	}
	if source.window != 15*time.Minute || source.top != repository.MaxProcessTimelineGroups || source.rank != "cpu_seconds" {
		t.Fatalf("query = (%s, %d, %q), want bounded 15m/%d/cpu_seconds", source.window, source.top, source.rank, repository.MaxProcessTimelineGroups)
	}
}

func TestLM16PinnedProcessRuleFlagsOwnedProcess(t *testing.T) {
	now := time.Date(2026, 12, 4, 14, 0, 0, 0, time.UTC)
	source := &processTimelineFixture{entries: []repository.ProcessTimelineEntry{{
		Owner: "typescript-code-graph", Comm: "sidecar", PID: 4242,
		CPUPct: 101.2, MaxCPUPct: 117, CPUSeconds: 9100, RSSKB: 92000, SampleCount: 40,
		FirstSeen: now.Add(-14 * time.Minute), LastSeen: now.Add(-15 * time.Second),
	}}}
	eval := NewSustainedProcessCPURule(source).Evaluate(context.Background(), AlertSnapshot{Now: now})
	if eval.Status != RuleSupported || len(eval.Conditions) != 1 {
		t.Fatalf("evaluation = %+v, want one supported pinned-process finding", eval)
	}
	condition := eval.Conditions[0]
	if condition.Key != "typescript-code-graph:sidecar" || condition.Severity != SeverityCritical {
		t.Fatalf("condition = %+v, want critical finding keyed by owner and process", condition)
	}
	if condition.Details["owner"] != "typescript-code-graph" || condition.Details["command"] != "sidecar" {
		t.Fatalf("details = %#v, want owner attribution", condition.Details)
	}
}

func TestSustainedProcessCPURuleTreatsSaturatedTimelineAsUnknown(t *testing.T) {
	entries := make([]repository.ProcessTimelineEntry, repository.MaxProcessTimelineGroups)
	rule := NewSustainedProcessCPURule(&processTimelineFixture{entries: entries})
	if got := rule.Evaluate(context.Background(), AlertSnapshot{Now: time.Now()}); got.Status != RuleUnsupported {
		t.Fatalf("saturated timeline status = %q, want unsupported rather than clear", got.Status)
	}
}

func TestSustainedProcessCPURuleRequiresFreshSustainedEvidence(t *testing.T) {
	now := time.Date(2026, 11, 15, 18, 0, 0, 0, time.UTC)
	base := repository.ProcessTimelineEntry{
		Owner: "typescript-code-graph", Comm: "sidecar", CPUPct: 99.5,
		SampleCount: 40, FirstSeen: now.Add(-14 * time.Minute), LastSeen: now.Add(-20 * time.Second),
	}
	for _, tc := range []struct {
		name   string
		mutate func(*repository.ProcessTimelineEntry)
	}{
		{name: "recently started", mutate: func(row *repository.ProcessTimelineEntry) { row.FirstSeen = now.Add(-7*time.Minute - 59*time.Second) }},
		{name: "stale sample", mutate: func(row *repository.ProcessTimelineEntry) { row.LastSeen = now.Add(-2 * time.Minute) }},
		{name: "insufficient samples", mutate: func(row *repository.ProcessTimelineEntry) { row.SampleCount = 9 }},
		{name: "below one core", mutate: func(row *repository.ProcessTimelineEntry) { row.CPUPct = 89.9 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := base
			tc.mutate(&row)
			rule := NewSustainedProcessCPURule(&processTimelineFixture{entries: []repository.ProcessTimelineEntry{row}})
			want := RuleSupported
			if tc.name == "stale sample" {
				want = RuleUnsupported
			}
			if got := rule.Evaluate(context.Background(), AlertSnapshot{Now: now}); got.Status != want || len(got.Conditions) != 0 {
				t.Fatalf("evaluation = %+v, want %s with no active conditions", got, want)
			}
		})
	}
}

func TestSustainedProcessCPURuleDoesNotTreatMissingOrFailedEvidenceAsClear(t *testing.T) {
	now := time.Now()
	if got := NewSustainedProcessCPURule(&processTimelineFixture{}).Evaluate(context.Background(), AlertSnapshot{Now: now}); got.Status != RuleUnsupported {
		t.Fatalf("empty timeline status = %q, want unsupported", got.Status)
	}
	if got := NewSustainedProcessCPURule(&processTimelineFixture{err: errors.New("db unavailable")}).Evaluate(context.Background(), AlertSnapshot{Now: now}); got.Status != RuleFailed {
		t.Fatalf("failed timeline status = %q, want failed", got.Status)
	}
	if !defaultSettings.AutoInvestigateCriticalRules[RuleSustainedProcessCPU] {
		t.Fatal("sustained process CPU critical rule must trigger the native investigation path by default")
	}
}

func TestProcessRankingOmissionCannotProveRecovery(t *testing.T) {
	source := &processTimelineFixture{}
	h := newEvaluatorHarness(t, NewSustainedProcessCPURule(source))
	tick := func(owner string, bounded bool) {
		now := h.clock.Now().Add(20 * time.Second)
		entry := repository.ProcessTimelineEntry{Owner: owner, Comm: "worker", CPUPct: 220, SampleCount: 40, FirstSeen: now.Add(-10 * time.Minute), LastSeen: now.Add(-10 * time.Second)}
		source.entries = []repository.ProcessTimelineEntry{entry}
		if bounded {
			source.entries = append(source.entries, make([]repository.ProcessTimelineEntry, sustainedProcessCPUTop-1)...)
		}
		h.pass(t, 20*time.Second)
	}
	for i := 0; i < 16; i++ {
		tick("first", false)
	}
	opened := h.open(t, RuleSustainedProcessCPU)
	if len(opened) != 1 {
		t.Fatal("first group did not open")
	}
	for i := 0; i < 16; i++ {
		tick("second", true)
	}
	if got := h.open(t, RuleSustainedProcessCPU); len(got) != 2 {
		t.Fatalf("bounded results lost an active group: %d alerts", len(got))
	}
	// Only a fresh and complete timeline can begin the clearance window.
	for i := 0; i < 15; i++ {
		tick("second", false)
	}
	if len(h.open(t, RuleSustainedProcessCPU)) != 2 {
		t.Fatal("cleared before five minutes of complete evidence")
	}
	tick("second", false)
	remaining := h.open(t, RuleSustainedProcessCPU)
	if len(remaining) != 1 || remaining[0].Details["owner"] != "second" {
		t.Fatal("wrong group cleared")
	}
	closed, err := h.repo.GetAlert(context.Background(), opened[0].ID)
	if err != nil || closed.ResolvedAt == nil || closed.Details["owner"] != "first" || closed.Details["sample_count"] != int64(40) {
		t.Fatalf("missing attribution after recovery: %+v %v", closed, err)
	}
}

func TestProcessRankingRejectsInvalidMeasurements(t *testing.T) {
	now := time.Now()
	for _, cpu := range []float64{math.NaN(), math.Inf(1), -1} {
		source := &processTimelineFixture{entries: []repository.ProcessTimelineEntry{{Owner: "owner", Comm: "task", SampleCount: 30, FirstSeen: now.Add(-12 * time.Minute), LastSeen: now, CPUPct: cpu}}}
		got := NewSustainedProcessCPURule(source).Evaluate(context.Background(), AlertSnapshot{Now: now})
		if got.Status == RuleSupported || len(got.Conditions) != 0 {
			t.Fatalf("accepted invalid CPU measurement %v", cpu)
		}
	}
}
