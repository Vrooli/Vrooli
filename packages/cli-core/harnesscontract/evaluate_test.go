package harnesscontract

import (
	"testing"
	"time"
)

func TestEvaluateModelCombinesAdmissionAndMeasurement(t *testing.T) {
	contract := mustLoad(t)
	contract.Measurement.MinTurns = 2
	report := contract.SummarizeTelemetry(Telemetry{Turns: []TurnRecord{
		{Model: "m", HasText: true, Usage: Usage{InputTokens: 100, CachedInputTokens: 900}},
		{Model: "m", HasText: true, Usage: Usage{InputTokens: 100, CachedInputTokens: 900}},
	}})
	evaluation := contract.EvaluateModel(report, "m", Decision{Admitted: true, Role: "code.local", Reason: "probes passed"})
	if !evaluation.Admitted || !evaluation.Measured || !evaluation.Pass {
		t.Fatalf("evaluation = %+v", evaluation)
	}
	if evaluation.Turns != 2 || evaluation.CacheReadShare < 0.89 {
		t.Fatalf("measured = %+v", evaluation)
	}
	if evaluation.Explain() == "" {
		t.Fatal("explanation must not be empty")
	}
}

func TestEvaluateModelFailsWhenMeasuredBehaviorBreaksThreshold(t *testing.T) {
	contract := mustLoad(t)
	contract.Measurement.MinTurns = 2
	contract.Measurement.MaxEmptyCompletionRate = 0.10
	report := contract.SummarizeTelemetry(Telemetry{Turns: []TurnRecord{
		{Model: "m", HasText: false},
		{Model: "m", HasText: true},
	}})
	evaluation := contract.EvaluateModel(report, "m", Decision{Admitted: true})
	if evaluation.Pass {
		t.Fatalf("empty completion above the ceiling must fail: %+v", evaluation)
	}
	if len(evaluation.Findings) == 0 {
		t.Fatal("expected the calibration finding to be attached")
	}
}

func TestEvaluateModelWithoutLiveSampleUsesAdmission(t *testing.T) {
	contract := mustLoad(t)
	evaluation := contract.EvaluateModel(TelemetryReport{}, "gemma4:12b", Decision{Admitted: true})
	if !evaluation.Pass || evaluation.Measured {
		t.Fatalf("evaluation = %+v", evaluation)
	}
	evaluation = contract.EvaluateModel(TelemetryReport{}, "gemma4:12b", Decision{Admitted: false, Reason: "no evidence"})
	if evaluation.Pass {
		t.Fatalf("a refused model must not pass: %+v", evaluation)
	}
}

func TestEvaluateModelMatchesBareAndQualifiedIdentities(t *testing.T) {
	contract := mustLoad(t)
	contract.Measurement.MinTurns = 1
	at := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	report := contract.SummarizeTelemetry(Telemetry{Turns: []TurnRecord{
		{Model: "gemma4:12b", Provider: "ollama", HasText: true, At: at},
	}})
	evaluation := contract.EvaluateModel(report, "gemma4:12b", Decision{Admitted: true})
	if !evaluation.Measured || evaluation.Turns != 1 {
		t.Fatalf("bare identity did not match qualified telemetry: %+v", evaluation)
	}
}
