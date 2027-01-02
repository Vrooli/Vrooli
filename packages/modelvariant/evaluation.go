package modelvariant

import (
	"fmt"
	"maps"
	"math"
	"sort"
	"strings"
)

// GatePolicy is the promotion gate. MinDelta is the required improvement on the
// primary metric. Tolerance switches the primary check to non-inferiority: the
// candidate may regress by at most this amount, which is the correct policy for
// preservation recipes such as export, quantize, and merge. Guardrails maps a
// metric to the maximum tolerated regression. LowerIsBetter flips the sign for
// metrics such as latency or refusal rate.
type GatePolicy struct {
	PrimaryMetric   string             `json:"primary_metric"`
	MinDelta        float64            `json:"min_delta"`
	MinPrimary      float64            `json:"min_primary,omitempty"`
	Tolerance       float64            `json:"tolerance,omitempty"`
	RequireFidelity bool               `json:"require_fidelity,omitempty"`
	GuardrailCases  map[string]int     `json:"guardrail_cases,omitempty"`
	Guardrails      map[string]float64 `json:"guardrails,omitempty"`
	// SpeechRateCeilings bounds candidate error rates independently of baseline.
	SpeechRateCeilings map[string]float64 `json:"speech_rate_ceilings,omitempty"`
	LowerIsBetter      map[string]bool    `json:"lower_is_better,omitempty"`
}

// GatePolicyFor derives the gate from the plan's evaluation pin.
func GatePolicyFor(plan Plan) GatePolicy {
	return GatePolicy{
		PrimaryMetric:      plan.Evaluation.PrimaryMetric,
		MinDelta:           plan.Evaluation.MinDelta,
		MinPrimary:         plan.Evaluation.MinPrimary,
		Tolerance:          plan.Evaluation.Tolerance,
		RequireFidelity:    plan.Evaluation.RequireFidelity,
		GuardrailCases:     maps.Clone(plan.Evaluation.GuardrailCases),
		Guardrails:         maps.Clone(plan.Evaluation.Guardrails),
		SpeechRateCeilings: maps.Clone(plan.Evaluation.SpeechRateCeilings),
	}
}

// RequireSpeechLimits checks that the evaluation preserves required speech cohorts.
// A caller can tighten a recorded speech limit, but cannot remove it
// or turn a regression into an improvement through a policy override.
func RequireSpeechLimits(required, ceilings map[string]float64, policy GatePolicy) error {
	for _, name := range sortedKeys(ceilings) {
		limit, ok := policy.SpeechRateCeilings[name]
		if !ok || !(limit <= ceilings[name]) {
			return fmt.Errorf("%w: speech ceiling %q must be at most %g", ErrInvalidPlan, name, ceilings[name])
		}
	}
	for _, name := range sortedKeys(policy.SpeechRateCeilings) {
		limit := policy.SpeechRateCeilings[name]
		_, guarded := policy.Guardrails[name]
		if !guarded || !speechErrorRate(name) || !validSpeechRate(name, limit) || !isLowerBetter(name, policy.LowerIsBetter) {
			return fmt.Errorf("%w: invalid or unguarded speech ceiling %q", ErrInvalidPlan, name)
		}
	}

	for _, name := range sortedKeys(required) {
		if !speechErrorRate(name) {
			continue
		}
		limit, ok := policy.Guardrails[name]
		if !ok || !(limit >= 0 && limit <= required[name]) || math.IsInf(limit, 0) || !isLowerBetter(name, policy.LowerIsBetter) {
			return fmt.Errorf("%w: speech guardrail %q requires a lower-is-better rate limit between zero and %g", ErrInvalidPlan, name, required[name])
		}
	}
	return nil
}

// Gate decides whether a held-out result may promote the candidate.
func Gate(e EvaluationResult, plan Plan, policy GatePolicy) (GateDecision, error) {
	if err := ValidateEvaluation(e); err != nil {
		return GateDecision{}, err
	}
	if err := RequireSpeechLimits(plan.Evaluation.Guardrails, plan.Evaluation.SpeechRateCeilings, policy); err != nil {
		return GateDecision{}, err
	}
	if e.JobID != plan.JobID {
		return GateDecision{}, fmt.Errorf("%w: evaluation job %q does not match plan %q", ErrInvalidPlan, e.JobID, plan.JobID)
	}
	if e.SuiteID != plan.Evaluation.SuiteID || e.SuiteRevision != plan.Evaluation.SuiteRevision || e.CaseManifestSHA != plan.Evaluation.CaseManifestSHA || e.GraderRevision != plan.Evaluation.GraderRevision {
		return GateDecision{}, fmt.Errorf("%w: evaluation suite identity does not match the plan", ErrInvalidPlan)
	}
	if e.Split != plan.Evaluation.Split {
		return GateDecision{}, fmt.Errorf("%w: evaluation split %q does not match plan %q", ErrInvalidPlan, e.Split, plan.Evaluation.Split)
	}
	expectedBase := plan.PrimaryInputSHA()
	if plan.BaseRuntimeIdentity != nil && plan.BaseRuntimeIdentity.ArtifactSHA != "" {
		expectedBase = plan.BaseRuntimeIdentity.ArtifactSHA
	}
	if expectedBase != "" && e.BaseDigest != expectedBase {
		return GateDecision{}, fmt.Errorf("%w: evaluation base digest does not match the planned base artifact", ErrInvalidPlan)
	}
	metric := strings.TrimSpace(policy.PrimaryMetric)
	if metric == "" {
		metric = plan.Evaluation.PrimaryMetric
	}
	if metric == "" {
		return GateDecision{}, fmt.Errorf("%w: gate has no primary metric", ErrInvalidPlan)
	}
	baseValue, ok := e.BaseMetrics[metric]
	if !ok {
		return GateDecision{}, fmt.Errorf("%w: evaluation has no base value for %q", ErrInvalidPlan, metric)
	}
	candidateValue, ok := e.CandidateMetrics[metric]
	if !ok {
		return GateDecision{}, fmt.Errorf("%w: evaluation has no candidate value for %q", ErrInvalidPlan, metric)
	}
	if speechErrorRate(metric) && (!validSpeechRate(metric, baseValue) || !validSpeechRate(metric, candidateValue)) {
		return GateDecision{}, fmt.Errorf("%w: invalid primary speech rate %q", ErrInvalidPlan, metric)
	}
	decision := GateDecision{Deltas: map[string]float64{}}
	delta := candidateValue - baseValue
	lower := isLowerBetter(metric, policy.LowerIsBetter)
	if lower {
		delta = -delta
	}
	decision.Deltas[metric] = delta
	if policy.MinPrimary > 0 && lower && candidateValue > policy.MinPrimary+1e-9 {
		decision.Reasons = append(decision.Reasons, fmt.Sprintf("primary metric %q is %.6g, above the required production ceiling %.6g", metric, candidateValue, policy.MinPrimary))
	} else if policy.MinPrimary > 0 && !lower && candidateValue < policy.MinPrimary-1e-9 {
		decision.Reasons = append(decision.Reasons, fmt.Sprintf("primary metric %q is %.6g, below the required production floor %.6g", metric, candidateValue, policy.MinPrimary))
	}
	if e.Decision != "pass" {
		decision.Reasons = append(decision.Reasons, "the grader marked the candidate failed")
	}
	if policy.RequireFidelity {
		switch {
		case e.Fidelity == nil:
			decision.Reasons = append(decision.Reasons, "preservation recipe requires an artifact fidelity receipt")
		case e.Fidelity.Schema != "model-forge.gguf-export-fidelity/v1":
			decision.Reasons = append(decision.Reasons, "artifact fidelity receipt has an unknown schema")
		case !e.Fidelity.OK:
			decision.Reasons = append(decision.Reasons, "artifact fidelity check failed")
		case e.Fidelity.GGUFSHA256 != e.CandidateDigest:
			decision.Reasons = append(decision.Reasons, "artifact fidelity receipt does not match the evaluated candidate digest")
		case !e.Fidelity.TemplateOK:
			decision.Reasons = append(decision.Reasons, "artifact fidelity receipt reports a chat-template mismatch")
		case e.Fidelity.SourceSHA256 != "" && !fidelitySourceMatchesPlan(plan, e.Fidelity.SourceSHA256):
			decision.Reasons = append(decision.Reasons, "artifact fidelity receipt source digest does not match the planned base weights")
		}
	}
	if policy.Tolerance > 0 {
		if delta < -policy.Tolerance-1e-9 {
			decision.Reasons = append(decision.Reasons, fmt.Sprintf("primary metric %q regressed by %.6g, beyond the allowed non-inferiority tolerance %.6g", metric, -delta, policy.Tolerance))
		}
	} else if delta < policy.MinDelta-1e-9 {
		decision.Reasons = append(decision.Reasons, fmt.Sprintf("primary metric %q improved by %.6g, below the required %.6g", metric, delta, policy.MinDelta))
	}
	for _, metricName := range sortedKeysInt(policy.GuardrailCases) {
		if speechErrorRate(metricName) {
			decision.Reasons = append(decision.Reasons, fmt.Sprintf("speech metric %q requires a rate guardrail, not a case budget", metricName))
			continue
		}
		allowed := policy.GuardrailCases[metricName]
		additional := additionalGuardrailCases(e, metricName)
		decision.Deltas[metricName+"_cases"] = float64(additional)
		if additional > allowed {
			decision.Reasons = append(decision.Reasons, fmt.Sprintf("guardrail %q added %d failing cases; the case budget is %d", metricName, additional, allowed))
		}
	}
	for _, name := range sortedKeys(policy.Guardrails) {
		if _, caseBudget := policy.GuardrailCases[name]; caseBudget {
			// A finite suite is governed by its case budget, not by a rate
			// threshold that may be below one case.
			continue
		}
		threshold := policy.Guardrails[name]
		base, ok := e.BaseMetrics[name]
		if !ok {
			decision.Reasons = append(decision.Reasons, fmt.Sprintf("guardrail %q has no base value", name))
			continue
		}
		candidate, ok := e.CandidateMetrics[name]
		if !ok {
			decision.Reasons = append(decision.Reasons, fmt.Sprintf("guardrail %q has no candidate value", name))
			continue
		}
		if speechErrorRate(name) && (!validSpeechRate(name, base) || !validSpeechRate(name, candidate)) {
			decision.Reasons = append(decision.Reasons, fmt.Sprintf("guardrail %q has an invalid speech rate", name))
			continue
		}
		if limit, bounded := policy.SpeechRateCeilings[name]; bounded && candidate > limit {
			decision.Reasons = append(decision.Reasons, fmt.Sprintf("guardrail %q candidate rate %.6g exceeds absolute ceiling %.6g", name, candidate, limit))
		}
		guardDelta := candidate - base
		if isLowerBetter(name, policy.LowerIsBetter) {
			guardDelta = -guardDelta
		}
		decision.Deltas[name] = guardDelta
		if guardDelta < -threshold-1e-9 {
			decision.Reasons = append(decision.Reasons, fmt.Sprintf("guardrail %q regressed by %.6g, beyond the allowed %.6g", name, -guardDelta, threshold))
		}
	}
	decision.Pass = len(decision.Reasons) == 0
	return decision, nil
}

// IsLowerBetterMetric reports the conventional direction for common negative
// metrics, so an unconfigured gate does not treat more refusals or more latency
// as an improvement.
func IsLowerBetterMetric(name string) bool {
	if speechErrorRate(name) {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "refusal_rate", "slop_rate", "toxicity_rate", "hallucination_rate", "error_rate",
		"latency", "latency_ms", "p50_latency_ms", "p95_latency_ms", "p99_latency_ms",
		"cost", "cost_usd", "vram_bytes", "ram_bytes", "output_tokens", "response_tokens",
		"response_length", "token_count":
		return true
	default:
		return false
	}
}

func validSpeechRate(name string, value float64) bool {
	// Edit rates can exceed one. Insertion probability is bounded.
	metric, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(name)), ".")
	return value >= 0 && !math.IsInf(value, 0) && (metric != "false_insertion_rate" || value <= 1)
}

func speechErrorRate(name string) bool {
	// Separate speech cohorts share a metric direction, but their full keys
	// must stay distinct when comparing values and applying guardrails.
	metric, cohort, scoped := strings.Cut(strings.ToLower(strings.TrimSpace(name)), ".")
	switch metric {
	case "word_error_rate", "wer", "character_error_rate", "cer", "false_insertion_rate":
		return !scoped || strings.TrimSpace(cohort) != ""
	}
	return false
}

// additionalGuardrailCases counts the cases where the candidate crossed a
// binary guardrail that the base did not. It is the right policy for a finite
// suite: one case is the smallest observable change.
func additionalGuardrailCases(e EvaluationResult, metric string) int {
	count := 0
	switch metric {
	case "pass_rate":
		for _, c := range e.Cases {
			if c.BasePassed && !c.Passed {
				count++
			}
		}
	case "refusal_rate":
		for _, c := range e.Cases {
			if c.Metrics["refusal"] > 0 && c.Metrics["base_refusal"] == 0 {
				count++
			}
		}
	case "slop_rate":
		for _, c := range e.Cases {
			if c.Metrics["slop"] > 0 && c.Metrics["base_slop"] == 0 {
				count++
			}
		}
	default:
		base := e.BaseMetrics[metric]
		candidate := e.CandidateMetrics[metric]
		cases := len(e.Cases)
		if cases > 0 && candidate > base {
			count = int(math.Ceil((candidate - base) * float64(cases) / math.Max(base, 1e-9)))
		}
	}
	return count
}

func sortedKeysInt(values map[string]int) []string {
	out := make([]string, 0, len(values))
	for key := range values {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func fidelitySourceMatchesPlan(plan Plan, digest string) bool {
	if strings.TrimSpace(digest) == "" {
		return true
	}
	// The fidelity source must be one of the plan's base files. For an export
	// that is the safetensors weights; for a quantize step it is the immediate
	// source GGUF.
	for _, file := range plan.Base.Files {
		if file.SHA256 == digest {
			return true
		}
	}
	return false
}

func isLowerBetter(name string, explicit map[string]bool) bool {
	if explicit != nil {
		if value, ok := explicit[name]; ok {
			return value
		}
	}
	return IsLowerBetterMetric(name)
}

// GateReasonSummary returns a stable, comma-separated reason list.
func GateReasonSummary(d GateDecision) string {
	if len(d.Reasons) == 0 {
		return "passed"
	}
	reasons := append([]string(nil), d.Reasons...)
	sort.Strings(reasons)
	return strings.Join(reasons, "; ")
}
