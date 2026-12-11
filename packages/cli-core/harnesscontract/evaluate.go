package harnesscontract

import (
	"fmt"
	"strings"
)

// ModelEvaluation is the answer Agent Manager needs before trusting a model:
// was it admitted by measured evidence, and does its observed production
// behavior still match the contract thresholds?
type ModelEvaluation struct {
	Model                 string               `json:"model"`
	Role                  string               `json:"role,omitempty"`
	Admitted              bool                 `json:"admitted"`
	AdmissionReason       string               `json:"admission_reason,omitempty"`
	Measured              bool                 `json:"measured"`
	Turns                 int                  `json:"turns,omitempty"`
	EmptyCompletionRate   float64              `json:"empty_completion_rate,omitempty"`
	UnclassifiedErrorRate float64              `json:"unclassified_error_rate,omitempty"`
	CacheReadShare        float64              `json:"cache_read_share,omitempty"`
	AvgTurnMS             int64                `json:"avg_turn_ms,omitempty"`
	Phases                LatencyBreakdown     `json:"phases,omitempty"`
	Findings              []CalibrationFinding `json:"findings,omitempty"`
	Pass                  bool                 `json:"pass"`
}

// EvaluateModel combines the admission decision with the model's measured
// telemetry. A model without a live sample passes on admission alone; a model
// with enough turns must also be inside its measured thresholds. This is the
// bridge between deterministic probe evidence and production behavior.
func (c *Contract) EvaluateModel(report TelemetryReport, model string, decision Decision) ModelEvaluation {
	evaluation := ModelEvaluation{
		Model:           model,
		Role:            decision.Role,
		Admitted:        decision.Admitted,
		AdmissionReason: decision.Reason,
	}
	measured, ok := findModelTelemetry(report, model)
	if !ok {
		evaluation.Pass = decision.Admitted
		return evaluation
	}
	evaluation.Measured = measured.Turns > 0
	evaluation.Turns = measured.Turns
	evaluation.EmptyCompletionRate = ratio(measured.EmptyTurns, measured.Turns)
	evaluation.CacheReadShare = measured.CacheReadShare
	evaluation.AvgTurnMS = measured.AvgTurnMS
	evaluation.Phases = measured.Phases
	unknown := 0
	totalErrors := 0
	for _, category := range measured.Errors {
		totalErrors += category.Count
		if category.Category == c.ErrorTaxonomy.Default {
			unknown += category.Count
		}
	}
	evaluation.UnclassifiedErrorRate = ratio(unknown, totalErrors)
	for _, finding := range report.Calibration {
		if finding.Model == measured.Model {
			evaluation.Findings = append(evaluation.Findings, finding)
		}
	}
	evaluation.Pass = decision.Admitted
	for _, finding := range evaluation.Findings {
		if finding.Severity == SeverityError {
			evaluation.Pass = false
			break
		}
	}
	return evaluation
}

// findModelTelemetry accepts a policy identity (gemma4:12b) and a normalized
// telemetry identity (ollama/gemma4:12b) as the same model. A bare identity that
// matches more than one provider is ambiguous and is treated as absent rather
// than attributing another provider's behavior to this model.
func findModelTelemetry(report TelemetryReport, model string) (ModelTelemetry, bool) {
	model = strings.TrimSpace(model)
	for _, entry := range report.Models {
		if entry.Model == model {
			return entry, true
		}
	}
	if !strings.Contains(model, "/") {
		for _, entry := range report.Models {
			if entry.Model == "ollama/"+model {
				return entry, true
			}
		}
	}
	var match *ModelTelemetry
	for _, entry := range report.Models {
		if !strings.HasSuffix(entry.Model, "/"+model) {
			continue
		}
		if match != nil {
			return ModelTelemetry{}, false
		}
		copied := entry
		match = &copied
	}
	if match == nil {
		return ModelTelemetry{}, false
	}
	return *match, true
}

// Explain renders the evaluation as one operator sentence.
func (e ModelEvaluation) Explain() string {
	if !e.Admitted {
		return fmt.Sprintf("%s is not admitted: %s", e.Model, e.AdmissionReason)
	}
	if !e.Measured {
		return fmt.Sprintf("%s is admitted; no live sample yet", e.Model)
	}
	status := "within thresholds"
	if !e.Pass {
		status = "outside thresholds"
	}
	explanation := fmt.Sprintf("%s is admitted and %s over %d turns (empty %.1f%%, unclassified %.1f%%)",
		e.Model, status, e.Turns, e.EmptyCompletionRate*100, e.UnclassifiedErrorRate*100)
	if e.Phases.Samples > 0 {
		explanation += fmt.Sprintf("; phases ttft=%dms generation=%dms tool=%dms settlement=%dms",
			e.Phases.FirstTokenMS, e.Phases.GenerationMS, e.Phases.ToolMS, e.Phases.SettlementMS)
	}
	return explanation
}
