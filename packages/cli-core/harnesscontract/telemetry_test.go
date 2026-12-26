package harnesscontract

import (
	"strings"
	"testing"
	"time"
)

func TestSummarizeTelemetryAggregatesUsageAndClassifiesErrors(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	telemetry := Telemetry{
		Sessions: []SessionRecord{
			{ID: "s1", Model: "deepseek-v4.1-flash", Provider: "opencode-go", Agent: "build"},
		},
		Turns: []TurnRecord{
			{
				SessionID: "s1", Model: "deepseek-v4.1-flash", Provider: "opencode-go", Agent: "build",
				HasText: true, FinishReason: "stop", Cost: 0.10, At: at,
				Usage: Usage{InputTokens: 1000, CachedInputTokens: 9000, OutputTokens: 500},
			},
			{
				SessionID: "s1", Model: "deepseek-v4.1-flash", Provider: "opencode-go", Agent: "build",
				HasToolCalls: true, FinishReason: "tool-calls", Cost: 0.05, At: at,
				Usage: Usage{InputTokens: 500, CachedInputTokens: 4500, OutputTokens: 100},
				ToolCalls: []ToolCallRecord{
					{Name: "edit", Status: "error", Error: "Found 2 matches for oldString"},
					{Name: "read", Status: "completed"},
				},
			},
		},
	}
	report := contract.SummarizeTelemetry(telemetry)
	if report.Sessions != 1 || report.Turns != 2 || len(report.Models) != 1 {
		t.Fatalf("report = %+v", report)
	}
	model := report.Models[0]
	if model.Model != "opencode-go/deepseek-v4.1-flash" {
		t.Fatalf("model key = %q", model.Model)
	}
	if model.Turns != 2 || model.ToolCalls != 2 || model.ToolErrors != 1 {
		t.Fatalf("model = %+v", model)
	}
	if model.Usage.InputTokens != 1500 || model.Usage.CachedInputTokens != 13500 || model.Usage.OutputTokens != 600 {
		t.Fatalf("usage = %+v", model.Usage)
	}
	if model.Cost < 0.149 || model.Cost > 0.151 {
		t.Fatalf("cost = %f", model.Cost)
	}
	if !model.CacheObserved || model.CacheReadShare <= 0.85 {
		t.Fatalf("cache share = %f observed=%t", model.CacheReadShare, model.CacheObserved)
	}
	if len(model.Errors) != 1 || model.Errors[0].Category != "tool_argument_invalid" {
		t.Fatalf("errors = %+v", model.Errors)
	}
	if report.Totals.Turns != 2 || report.Totals.Cost < 0.149 || report.Totals.Cost > 0.151 {
		t.Fatalf("totals = %+v", report.Totals)
	}
}

func TestCalibrationFlagsMeasuredFailures(t *testing.T) {
	contract, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	contract.Measurement.MinTurns = 2
	contract.Measurement.MinCompactions = 1
	contract.Measurement.MaxEmptyCompletionRate = 0.10
	contract.Measurement.MaxCompactionFailureRate = 0.0
	contract.Measurement.MinCacheReadShare = 0.50
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	telemetry := Telemetry{
		Turns: []TurnRecord{
			{Model: "m", HasText: false, HasToolCalls: false, At: at, Usage: Usage{InputTokens: 100}},
			{Model: "m", HasText: true, At: at, Usage: Usage{InputTokens: 100}},
		},
		Compactions: []CompactionRecord{
			{Model: "m", Status: "failed", Error: "summary reached output token limit", At: at},
		},
	}
	report := contract.SummarizeTelemetry(telemetry)
	if report.Pass {
		t.Fatal("expected a failing calibration")
	}
	codes := findingCodes(report.Calibration)
	for _, want := range []string{"empty_completion_rate", "compaction_failure_rate"} {
		if !containsString(codes, want) {
			t.Fatalf("findings %v do not include %q", codes, want)
		}
	}
	// cache was never observed, so a local-style provider is not penalised.
	if containsString(codes, "cache_efficiency") {
		t.Fatalf("cache should not be judged without observed cache tokens: %v", codes)
	}
}

func TestCalibrationSkipsModelsBelowSampleFloor(t *testing.T) {
	contract, _ := Load("")
	contract.Measurement.MinTurns = 10
	report := contract.SummarizeTelemetry(Telemetry{Turns: []TurnRecord{{Model: "m", HasText: false}}})
	if !report.Pass {
		t.Fatalf("a model below the sample floor must not fail: %+v", report.Calibration)
	}
	if report.Models[0].Judged {
		t.Fatal("model below the sample floor must not be judged")
	}
}

func TestCalibrationWarnsWhenCachingIsUnderused(t *testing.T) {
	contract, _ := Load("")
	contract.Measurement.MinTurns = 1
	contract.Measurement.MinCacheReadShare = 0.80
	report := contract.SummarizeTelemetry(Telemetry{Turns: []TurnRecord{
		{Model: "m", HasText: true, Usage: Usage{InputTokens: 900, CachedInputTokens: 100}},
	}})
	if !report.Pass {
		t.Fatal("cache efficiency is advisory and must not fail the report")
	}
	if !containsString(findingCodes(report.Calibration), "cache_efficiency") {
		t.Fatalf("expected a cache_efficiency finding: %+v", report.Calibration)
	}
}

func findingCodes(findings []CalibrationFinding) []string {
	out := make([]string, 0, len(findings))
	for _, finding := range findings {
		out = append(out, finding.Code)
	}
	return out
}

func containsString(values []string, needle string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == needle {
			return true
		}
	}
	return false
}

func TestCompactionCountIsNotDoubleCounted(t *testing.T) {
	contract, _ := Load("")
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	telemetry := Telemetry{
		Sessions: []SessionRecord{{ID: "s1", Model: "m", Compactions: 2}},
		Compactions: []CompactionRecord{
			{SessionID: "s1", Model: "m", Status: "completed", At: at},
			{SessionID: "s1", Model: "m", Status: "completed", At: at},
		},
	}
	report := contract.SummarizeTelemetry(telemetry)
	if report.Models[0].Compactions != 2 {
		t.Fatalf("compactions = %d, want 2 (the event stream is authoritative)", report.Models[0].Compactions)
	}
}

func TestSessionCompactionCountIsUsedWhenEventsAreAbsent(t *testing.T) {
	contract, _ := Load("")
	report := contract.SummarizeTelemetry(Telemetry{
		Sessions: []SessionRecord{{ID: "s1", Model: "m", Compactions: 3}},
	})
	if report.Models[0].Compactions != 3 {
		t.Fatalf("compactions = %d, want the coarse session count", report.Models[0].Compactions)
	}
}

func TestTelemetryMeasuresTurnLatency(t *testing.T) {
	contract, _ := Load("")
	report := contract.SummarizeTelemetry(Telemetry{Turns: []TurnRecord{
		{Model: "m", HasText: true, DurationMS: 1000},
		{Model: "m", HasText: true, DurationMS: 3000},
		{Model: "m", HasText: true, DurationMS: contract.Measurement.MaxTurnSampleMS + 1},
		{Model: "m", HasText: true},
	}})
	model := report.Models[0]
	if model.TurnMS != 4000 || model.MaxTurnMS != 3000 || model.AvgTurnMS != 2000 {
		t.Fatalf("latency = total %d max %d avg %d", model.TurnMS, model.MaxTurnMS, model.AvgTurnMS)
	}
	if model.LatencySamples != 2 || model.OutlierTurns != 1 {
		t.Fatalf("latency samples = %d outliers = %d", model.LatencySamples, model.OutlierTurns)
	}
	if report.Totals.AvgTurnMS != 2000 {
		t.Fatalf("totals avg latency = %d", report.Totals.AvgTurnMS)
	}
}

func TestCalibrationWarnsOnTurnLatencyCeiling(t *testing.T) {
	contract, _ := Load("")
	contract.Measurement.MinTurns = 1
	contract.Measurement.MaxAvgTurnMS = 1000
	report := contract.SummarizeTelemetry(Telemetry{Turns: []TurnRecord{
		{Model: "m", HasText: true, DurationMS: 2000},
	}})
	if !containsString(findingCodes(report.Calibration), "turn_latency") {
		t.Fatalf("expected a turn_latency finding: %+v", report.Calibration)
	}
	if !report.Pass {
		t.Fatal("turn latency is advisory and must not fail the report")
	}
}

func TestErroredEmptyTurnIsNotAnEmptyCompletion(t *testing.T) {
	contract, _ := Load("")
	report := contract.SummarizeTelemetry(Telemetry{Turns: []TurnRecord{
		{Model: "m", FinishReason: "error", Error: "provider stream failed"},
		{Model: "m", FinishReason: "stop"},
	}})
	model := report.Models[0]
	if model.EmptyTurns != 1 {
		t.Fatalf("empty turns = %d, want only the non-error empty turn", model.EmptyTurns)
	}
	if report.Errors.Total == 0 {
		t.Fatal("the errored turn must still be classified as an error")
	}
}

func TestTelemetryReportsValuesOutsideTheVocabulary(t *testing.T) {
	contract, _ := Load("")
	report := contract.SummarizeTelemetry(Telemetry{
		Turns: []TurnRecord{
			{Model: "m", HasText: true, FinishReason: "stop"},
			{Model: "m", HasText: true, FinishReason: "invented_reason"},
			{Model: "m", HasToolCalls: true, FinishReason: "tool-calls", ToolCalls: []ToolCallRecord{
				{Name: "read", Status: "completed"},
				{Name: "shell", Status: "mystery"},
			}},
		},
		Compactions: []CompactionRecord{{Model: "m", Status: "completed"}},
	})
	if len(report.Unmapped) != 2 {
		t.Fatalf("unmapped = %+v", report.Unmapped)
	}
	if report.Unmapped[0].Kind != ObservedFinishReason || report.Unmapped[0].Value != "invented_reason" {
		t.Fatalf("unmapped[0] = %+v", report.Unmapped[0])
	}
	if report.Unmapped[1].Kind != ObservedToolStatus || report.Unmapped[1].Value != "mystery" {
		t.Fatalf("unmapped[1] = %+v", report.Unmapped[1])
	}
	if !containsString(findingCodes(report.Calibration), "unmapped_observed_value") {
		t.Fatalf("expected an unmapped_observed_value finding: %+v", report.Calibration)
	}
}

func TestTelemetryVocabularyCoversObservedHarnessValues(t *testing.T) {
	// The live harness emits these; if a value stops mapping, the model has
	// drifted and this test fails before an operator sees a silent gap.
	contract, _ := Load("")
	for _, tc := range []struct{ kind, value string }{
		{ObservedFinishReason, "stop"},
		{ObservedFinishReason, "tool-calls"},
		{ObservedFinishReason, "length"},
		{ObservedFinishReason, "unknown"},
		{ObservedFinishReason, ""},
		{ObservedFinishReason, "error"},
		{ObservedFinishReason, "cancelled"},
		{ObservedToolStatus, "completed"},
		{ObservedToolStatus, "error"},
		{ObservedToolStatus, "running"},
		{ObservedToolStatus, "cancelled"},
		{ObservedCompactionStatus, "completed"},
		{ObservedCompactionStatus, "failed"},
		{ObservedCompactionStatus, "cancelled"},
	} {
		if _, ok := contract.ObservedState(tc.kind, tc.value); !ok {
			t.Fatalf("%s value %q is not mapped", tc.kind, tc.value)
		}
	}
}

func TestCompactionReliabilityIsJudgedWithoutTurnVolume(t *testing.T) {
	contract, _ := Load("")
	contract.Measurement.MinTurns = 100
	contract.Measurement.MinCompactions = 2
	contract.Measurement.MaxCompactionFailureRate = 0.10
	report := contract.SummarizeTelemetry(Telemetry{Compactions: []CompactionRecord{
		{Model: "m", Status: "failed", ErrorType: "compaction.failed", Error: "summary reached output token limit"},
		{Model: "m", Status: "failed", ErrorType: "compaction.failed", Error: "summary reached output token limit"},
	}})
	if report.Pass {
		t.Fatal("a failing compaction rate must fail even when the model has no turns")
	}
	if !containsString(findingCodes(report.Calibration), "compaction_failure_rate") {
		t.Fatalf("expected a compaction_failure_rate finding: %+v", report.Calibration)
	}
}

func TestPhaseLatencyIsMeasuredPerModelAndCalibratesTheDominantPhase(t *testing.T) {
	contract, _ := Load("")
	contract.Measurement.MinTurns = 2
	contract.Measurement.MaxAvgFirstTokenMS = 1500
	report := contract.SummarizeTelemetry(Telemetry{Turns: []TurnRecord{
		{Model: "m", HasText: true, DurationMS: 6500, Phases: &TurnPhases{FirstTokenMS: 1000, GenerationMS: 2000, ToolMS: 3000, SettlementMS: 500}},
		{Model: "m", HasText: true, DurationMS: 9000, Phases: &TurnPhases{FirstTokenMS: 3000, GenerationMS: 4000, ToolMS: 1000, SettlementMS: 1000}},
	}})
	if len(report.Models) != 1 {
		t.Fatalf("models = %+v", report.Models)
	}
	phases := report.Models[0].Phases
	if phases.Samples != 2 || phases.FirstTokenMS != 2000 || phases.GenerationMS != 3000 || phases.ToolMS != 2000 || phases.SettlementMS != 750 {
		t.Fatalf("phases = %+v", phases)
	}
	if totals := report.Totals.Phases; totals.Samples != 2 || totals.FirstTokenMS != 2000 {
		t.Fatalf("totals phases = %+v", totals)
	}
	if !containsString(findingCodes(report.Calibration), "first_token_latency") {
		t.Fatalf("expected first_token_latency finding: %+v", report.Calibration)
	}
}
