package services

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

type combinedReplayEvent struct {
	At          string  `json:"at"`
	Type        string  `json:"type"`
	Host        string  `json:"host"`
	Cycle       string  `json:"cycle"`
	Generation  int     `json:"generation"`
	Disposition string  `json:"disposition"`
	State       string  `json:"state"`
	Signal      string  `json:"signal"`
	Value       float64 `json:"value"`
	Unit        string  `json:"unit"`
	Source      string  `json:"source"`
	ObservedAt  string  `json:"observed_at"`
	AttemptedAt string  `json:"attempted_at"`
	Reason      string  `json:"reason"`
}

type combinedReplayFixture struct {
	Events   []combinedReplayEvent `json:"events"`
	Expected struct {
		CPUIncidentSeverity string `json:"cpuIncidentSeverity"`
	} `json:"expected"`
}

// This replays the shared synthetic two-machine fixture through the production
// CPU alert rule. The fixture's labels are useful only if the actual rule agrees:
// high measured CPU opens a condition, collector loss becomes unknown, and a
// fresh measured zero clears it. Discarded late responses never enter the rule.
func TestCombinedMachineReplayMatchesProductionCPUAlertRule(t *testing.T) {
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate test source")
	}
	fixturePath := filepath.Join(filepath.Dir(sourceFile), "../../../bas/presentation/combined-machine-replay.json")
	data, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read combined replay fixture: %v", err)
	}
	var fixture combinedReplayFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("decode combined replay fixture: %v", err)
	}

	var incident, switched, lost, recovery *combinedReplayEvent
	for i := range fixture.Events {
		event := &fixture.Events[i]
		switch {
		case event.Type == "sample" && event.Host == "machine-a" && event.Cycle == "a-1":
			incident = event
		case event.Type == "sample" && event.Host == "machine-b" && event.Cycle == "b-1":
			switched = event
		case event.Type == "sample" && event.Host == "machine-a" && event.Cycle == "a-4":
			lost = event
		case event.Type == "sample" && event.Host == "machine-a" && event.Cycle == "a-5":
			recovery = event
		case event.Type == "late_response" && event.Disposition != "discard":
			t.Fatalf("late update must be discarded before rule evaluation: %+v", event)
		}
	}
	if incident == nil || switched == nil || lost == nil || recovery == nil {
		t.Fatalf("fixture lacks required incident/switch/loss/recovery events: %+v", fixture.Events)
	}

	evaluate := func(event *combinedReplayEvent) RuleEvaluation {
		now, err := time.Parse(time.RFC3339Nano, event.At)
		if err != nil {
			t.Fatalf("parse event time %q: %v", event.At, err)
		}
		state := models.MetricState{Status: event.State, Reason: event.Reason, Provenance: event.Source, Units: event.Unit, CycleID: event.Cycle}
		if event.ObservedAt != "" {
			state.ObservedAt, err = time.Parse(time.RFC3339Nano, event.ObservedAt)
			if err != nil {
				t.Fatalf("parse observation time %q: %v", event.ObservedAt, err)
			}
		}
		if event.State == "measured" {
			state.Value = event.Value
		}
		metrics := &models.MetricsResponse{CPUState: state, CPUUsage: event.Value, Timestamp: now}
		return (cpuUsageRule{}).Evaluate(context.Background(), AlertSnapshot{Now: now, Settings: defaultSettings, Metrics: metrics})
	}

	if got := evaluate(incident); got.Status != RuleSupported || len(got.Conditions) != 1 || got.Conditions[0].Severity != fixture.Expected.CPUIncidentSeverity {
		t.Fatalf("incident evaluation = %+v, want a %s CPU condition", got, fixture.Expected.CPUIncidentSeverity)
	}
	if got := evaluate(switched); got.Status != RuleSupported || len(got.Conditions) != 0 {
		t.Fatalf("machine B control evaluation = %+v, want a clear CPU rule", got)
	}
	if got := evaluate(lost); got.Status != RuleFailed || len(got.Conditions) != 0 {
		t.Fatalf("lost collector evaluation = %+v, want unknown/failed without a clear condition", got)
	}
	if got := evaluate(recovery); got.Status != RuleSupported || len(got.Conditions) != 0 {
		t.Fatalf("fresh measured zero evaluation = %+v, want a supported clear condition", got)
	}
}
