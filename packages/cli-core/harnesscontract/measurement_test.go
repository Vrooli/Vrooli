package harnesscontract

import (
	"path/filepath"
	"testing"
	"time"
)

func TestMeasurementEvidenceRoundTripsAndEvaluates(t *testing.T) {
	contract := mustLoad(t)
	contract.Measurement.MinTurns = 2
	contract.Measurement.MaxEmptyCompletionRate = 0.10
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	report := contract.SummarizeTelemetry(Telemetry{Turns: []TurnRecord{
		{Model: "m", HasText: false},
		{Model: "m", HasText: true},
	}})
	evidence := contract.MeasurementEvidence(report, contract.Harness.ID, now, MeasurementWindow{Since: now.Add(-time.Hour), Until: now})
	if evidence.Pass {
		t.Fatal("an empty-completion regression must make the evidence fail")
	}
	measurement, ok := evidence.ModelFor("m")
	if !ok || !measurement.Judged || measurement.Pass {
		t.Fatalf("measurement = %+v", measurement)
	}
	path := filepath.Join(t.TempDir(), "measurements.json")
	if err := WriteMeasurementEvidence(path, evidence); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadMeasurementEvidence(path)
	if err != nil {
		t.Fatal(err)
	}
	evaluation := contract.EvaluateMeasurement(loaded, "m", Decision{Admitted: true, Role: "code.local"})
	if !evaluation.Measured || evaluation.Pass {
		t.Fatalf("evaluation = %+v", evaluation)
	}
	if len(evaluation.Findings) == 0 {
		t.Fatal("expected a measured finding")
	}
}

func TestEvaluateMeasurementWithoutSampleUsesAdmission(t *testing.T) {
	contract := mustLoad(t)
	evaluation := contract.EvaluateMeasurement(nil, "gemma4:12b", Decision{Admitted: true})
	if !evaluation.Pass || evaluation.Measured {
		t.Fatalf("evaluation = %+v", evaluation)
	}
}

func TestMeasurementFindingsReportStaleAndRegression(t *testing.T) {
	contract := mustLoad(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	evidence := &MeasurementEvidence{
		GeneratedAt: now.Add(-30 * 24 * time.Hour),
		Models: map[string]ModelMeasurement{
			"ollama/m": {Model: "ollama/m", Turns: 100, Judged: true, Pass: false, EmptyCompletionRate: 0.3},
		},
	}
	findings := contract.MeasurementFindings(evidence, now)
	codes := map[string]bool{}
	for _, finding := range findings {
		codes[finding.Code] = true
	}
	if !codes["measurements_stale"] || !codes["measured_regression"] {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestMeasurementStatusFindingsDoNotDuplicatePerModelAdmissionFindings(t *testing.T) {
	contract := mustLoad(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	evidence := &MeasurementEvidence{
		GeneratedAt: now,
		Models: map[string]ModelMeasurement{
			"ollama/chat-only": {Model: "ollama/chat-only", Turns: 100, Judged: true, Pass: false},
		},
		GlobalFindings: []CalibrationFinding{{Severity: SeverityError, Code: "compaction_failure_rate", Model: "all", Message: "too many failures"}},
	}
	findings := contract.MeasurementStatusFindings(evidence, now)
	codes := map[string]bool{}
	for _, finding := range findings {
		codes[finding.Code] = true
	}
	if !codes["compaction_failure_rate"] {
		t.Fatalf("global finding missing: %+v", findings)
	}
	if codes["measured_regression"] {
		t.Fatalf("per-model regression belongs to admission, not the status view: %+v", findings)
	}
}

func TestMeasurementModelForRejectsAmbiguousBareIdentity(t *testing.T) {
	evidence := &MeasurementEvidence{Models: map[string]ModelMeasurement{
		"provider-a/m": {Model: "provider-a/m"},
		"provider-b/m": {Model: "provider-b/m"},
	}}
	if _, ok := evidence.ModelFor("m"); ok {
		t.Fatal("a bare identity matching two providers must not resolve to one of them")
	}
	if got, ok := evidence.ModelFor("provider-a/m"); !ok || got.Model != "provider-a/m" {
		t.Fatalf("exact identity = %+v, %t", got, ok)
	}
}

func TestMeasurementModelForPrefersTheLocalProviderForABareIdentity(t *testing.T) {
	evidence := &MeasurementEvidence{Models: map[string]ModelMeasurement{
		"ollama/gemma":  {Model: "ollama/gemma"},
		"hosted/gemma":  {Model: "hosted/gemma"},
	}}
	got, ok := evidence.ModelFor("gemma")
	if !ok || got.Model != "ollama/gemma" {
		t.Fatalf("bare local identity = %+v, %t", got, ok)
	}
}
