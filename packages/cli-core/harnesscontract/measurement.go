package harnesscontract

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MeasurementConfigEnv points at the durable measurement-evidence record.
const MeasurementConfigEnv = "VROOLI_HARNESS_MEASUREMENTS"

// MeasurementWindow records the observation window an evidence record covers.
type MeasurementWindow struct {
	Since time.Time `json:"since,omitempty"`
	Until time.Time `json:"until,omitempty"`
}

// ModelMeasurement is one model's durable measured behavior. It is the bridge
// between a live telemetry scan and an offline evaluation or conformance check.
type ModelMeasurement struct {
	Model                 string               `json:"model"`
	Provider              string               `json:"provider,omitempty"`
	Turns                 int                  `json:"turns"`
	EmptyTurns            int                  `json:"empty_turns"`
	EmptyCompletionRate   float64              `json:"empty_completion_rate"`
	UnclassifiedErrorRate float64              `json:"unclassified_error_rate"`
	CacheReadShare        float64              `json:"cache_read_share"`
	AvgTurnMS             int64                `json:"avg_turn_ms"`
	Phases                LatencyBreakdown     `json:"phases,omitempty"`
	ToolCalls             int                  `json:"tool_calls"`
	ToolErrors            int                  `json:"tool_errors"`
	Compactions           int                  `json:"compactions"`
	CompactionFailures    int                  `json:"compaction_failures"`
	Cost                  float64              `json:"cost"`
	Judged                bool                 `json:"judged"`
	Pass                  bool                 `json:"pass"`
	Findings              []CalibrationFinding `json:"findings,omitempty"`
}

// MeasurementEvidence is the durable result of one telemetry scan. It is
// separate from probe evidence: probes are deterministic admission; this is
// observed production behavior.
type MeasurementEvidence struct {
	SchemaVersion     string                      `json:"schema_version"`
	Harness           string                      `json:"harness"`
	GeneratedAt       time.Time                   `json:"generated_at"`
	Window            MeasurementWindow           `json:"window"`
	Models            map[string]ModelMeasurement `json:"models"`
	GlobalFindings    []CalibrationFinding        `json:"global_findings,omitempty"`
	ExcludedSynthetic int                         `json:"excluded_synthetic,omitempty"`
	Pass              bool                        `json:"pass"`
}

// MeasurementEvidence builds a durable record from one telemetry report.
func (c *Contract) MeasurementEvidence(report TelemetryReport, harness string, now time.Time, window MeasurementWindow) MeasurementEvidence {
	if window.Until.IsZero() {
		window.Until = now
	}
	evidence := MeasurementEvidence{
		SchemaVersion: SchemaVersion, Harness: harness, GeneratedAt: now, Window: window,
		Models: map[string]ModelMeasurement{}, ExcludedSynthetic: report.ExcludedSynthetic, Pass: true,
	}
	for _, model := range report.Models {
		if model.Turns == 0 {
			continue
		}
		measurement := ModelMeasurement{
			Model: model.Model, Provider: model.Provider, Turns: model.Turns,
			EmptyTurns: model.EmptyTurns, EmptyCompletionRate: ratio(model.EmptyTurns, model.Turns),
			CacheReadShare: model.CacheReadShare, AvgTurnMS: model.AvgTurnMS, Phases: model.Phases,
			ToolCalls: model.ToolCalls, ToolErrors: model.ToolErrors,
			Compactions: model.Compactions, CompactionFailures: model.CompactionFailures,
			Cost: model.Cost, Judged: model.Judged,
		}
		unknown, total := 0, 0
		for _, category := range model.Errors {
			total += category.Count
			if category.Category == c.ErrorTaxonomy.Default {
				unknown += category.Count
			}
		}
		measurement.UnclassifiedErrorRate = ratio(unknown, total)
		measurement.Pass = true
		for _, finding := range report.Calibration {
			if finding.Model != model.Model {
				continue
			}
			measurement.Findings = append(measurement.Findings, finding)
			if finding.Severity == SeverityError {
				measurement.Pass = false
			}
		}
		if !measurement.Pass {
			evidence.Pass = false
		}
		evidence.Models[model.Model] = measurement
	}
	for _, finding := range report.Calibration {
		if finding.Model == "all" {
			evidence.GlobalFindings = append(evidence.GlobalFindings, finding)
			if finding.Severity == SeverityError {
				evidence.Pass = false
			}
		}
	}
	return evidence
}

// LoadMeasurementEvidence reads a measurement record.
func LoadMeasurementEvidence(path string) (*MeasurementEvidence, error) {
	return loadStrictJSON[MeasurementEvidence](path, "harness measurement evidence")
}

// WriteMeasurementEvidence writes the record atomically with private mode.
func WriteMeasurementEvidence(path string, evidence MeasurementEvidence) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create measurement directory: %w", err)
	}
	temp, err := os.CreateTemp(directory, ".measurements-*")
	if err != nil {
		return fmt.Errorf("create measurement temp file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return fmt.Errorf("chmod measurement temp file: %w", err)
	}
	if err := writeJSONFile(temp, evidence); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close measurement temp file: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("replace measurement evidence: %w", err)
	}
	return nil
}

func writeJSONFile(file *os.File, value any) error {
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return fmt.Errorf("encode measurement evidence: %w", err)
	}
	return nil
}

// MeasurementPath resolves the durable measurement record. A caller lookup is
// an override; the process environment and then the home default follow.
func MeasurementPath(getenv func(string) string) string {
	return harnessStatePath(getenv, MeasurementConfigEnv, "measurements.json")
}

// ModelFor finds a model measurement by exact identity or bare suffix. A bare
// identity that matches more than one provider is ambiguous: returning an
// arbitrary provider's measurement would attribute one model's production
// behavior to another, so ambiguity is reported as absent.
func (e *MeasurementEvidence) ModelFor(model string) (*ModelMeasurement, bool) {
	if e == nil {
		return nil, false
	}
	model = strings.TrimSpace(model)
	if measurement, ok := e.Models[model]; ok {
		return &measurement, true
	}
	// A bare identity is local by construction, so an exact ollama identity is
	// the unambiguous match before the generic suffix scan.
	if !strings.Contains(model, "/") {
		if measurement, ok := e.Models["ollama/"+model]; ok {
			return &measurement, true
		}
	}
	var match *ModelMeasurement
	for key, measurement := range e.Models {
		if !strings.HasSuffix(key, "/"+model) {
			continue
		}
		if match != nil {
			return nil, false
		}
		copied := measurement
		match = &copied
	}
	if match == nil {
		return nil, false
	}
	return match, true
}

// EvaluateMeasurement combines probe admission with persisted measured behavior.
func (c *Contract) EvaluateMeasurement(evidence *MeasurementEvidence, model string, decision Decision) ModelEvaluation {
	evaluation := ModelEvaluation{
		Model: model, Role: decision.Role, Admitted: decision.Admitted, AdmissionReason: decision.Reason,
	}
	measurement, ok := evidence.ModelFor(model)
	if !ok || measurement.Turns == 0 {
		evaluation.Pass = decision.Admitted
		return evaluation
	}
	evaluation.Measured = true
	evaluation.Turns = measurement.Turns
	evaluation.EmptyCompletionRate = measurement.EmptyCompletionRate
	evaluation.UnclassifiedErrorRate = measurement.UnclassifiedErrorRate
	evaluation.CacheReadShare = measurement.CacheReadShare
	evaluation.AvgTurnMS = measurement.AvgTurnMS
	evaluation.Phases = measurement.Phases
	evaluation.Findings = append(evaluation.Findings, measurement.Findings...)
	evaluation.Pass = decision.Admitted && (!measurement.Judged || measurement.Pass)
	return evaluation
}

// MeasurementStatusFindings reports facts about the evidence record itself:
// whether it is stale and whether a harness-wide function (compaction) is
// outside its threshold. Per-model regressions belong to admission, where the
// measurement is joined to one model's probe evidence.
func (c *Contract) MeasurementStatusFindings(evidence *MeasurementEvidence, now time.Time) []Finding {
	if evidence == nil {
		return nil
	}
	var findings []Finding
	if evidence.GeneratedAt.IsZero() || now.Sub(evidence.GeneratedAt) > time.Duration(c.Measurement.MaxAgeDays)*24*time.Hour {
		findings = append(findings, Finding{
			Code: "measurements_stale", Severity: SeverityWarning,
			Message: fmt.Sprintf("measurement evidence is older than %d days; refresh it with harness measure --write", c.Measurement.MaxAgeDays),
		})
	}
	for _, finding := range evidence.GlobalFindings {
		findings = append(findings, Finding{
			Code: finding.Code, Severity: finding.Severity, Model: finding.Model, Message: finding.Message,
		})
	}
	return findings
}

// MeasurementFindings turns durable evidence into conformance findings. Stale
// evidence is advisory; a judged model outside its thresholds is a warning so a
// production regression is visible without turning a healthy probe gate into a
// hard failure. An optional scope limits per-model findings to the models the
// caller actually exposes; an omitted scope means every measured model.
func (c *Contract) MeasurementFindings(evidence *MeasurementEvidence, now time.Time, scope ...map[string]bool) []Finding {
	findings := c.MeasurementStatusFindings(evidence, now)
	if evidence == nil {
		return findings
	}
	inScope := func(model string) bool {
		if len(scope) == 0 || scope[0] == nil {
			return true
		}
		for key := range scope[0] {
			if key == model || strings.HasSuffix(model, "/"+key) || strings.HasSuffix(key, "/"+model) {
				return true
			}
		}
		return false
	}
	for _, measurement := range evidence.Models {
		if !measurement.Judged || measurement.Pass || !inScope(measurement.Model) {
			continue
		}
		findings = append(findings, Finding{
			Code: "measured_regression", Severity: SeverityWarning, Model: measurement.Model,
			Message: fmt.Sprintf("measured %d turns are outside the contract thresholds (empty %.1f%%, unclassified %.1f%%)",
				measurement.Turns, measurement.EmptyCompletionRate*100, measurement.UnclassifiedErrorRate*100),
		})
	}
	return findings
}
