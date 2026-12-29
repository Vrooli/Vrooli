package review

import (
	"encoding/json"
	"fmt"
	"strings"
)

type reviewHandoff struct {
	Verdict                string                  `json:"verdict"`
	AgentAssessment        string                  `json:"agent_assessment"`
	Evidence               []EvidenceItem          `json:"evidence"`
	CriterionVerdicts      []CriterionVerdict      `json:"criterion_verdicts"`
	ImprovementSuggestions []ImprovementSuggestion `json:"improvement_suggestions"`
	RegressionIntroduced   bool                    `json:"regression_introduced"`
	Notes                  []string                `json:"notes"`
	Summary                string                  `json:"summary"`
	Disposition            *Disposition            `json:"disposition,omitempty"`
}

type reviewTerminalResult struct {
	Outcome string        `json:"outcome"`
	Handoff reviewHandoff `json:"handoff"`
}

func FinalizeRoundFromResult(round *Round, result json.RawMessage, outcome string) error {
	outcome = strings.TrimSpace(outcome)
	if isReviewSuccessOutcome(outcome) {
		var terminal reviewTerminalResult
		if err := json.Unmarshal(result, &terminal); err != nil {
			return fmt.Errorf("decode independent review result: %w", err)
		}
		if terminal.Outcome != outcome {
			return fmt.Errorf("independent review result outcome %q does not match terminal outcome %q", terminal.Outcome, outcome)
		}
		if strings.TrimSpace(terminal.Handoff.Verdict) == "" {
			return fmt.Errorf("independent review result is missing handoff verdict")
		}
		if !reviewOutcomeMatchesVerdict(outcome, terminal.Handoff.Verdict) {
			return fmt.Errorf("independent review outcome %q contradicts handoff verdict %q", outcome, terminal.Handoff.Verdict)
		}
		applyReviewHandoff(round, terminal.Handoff)
		if err := round.TransitionStatus(RoundStatusComplete); err != nil {
			return err
		}
		normalized, err := normalizeRound(*round)
		if err != nil {
			return err
		}
		*round = normalized
	} else {
		if outcome != "" && outcome != "failed" {
			return fmt.Errorf("independent review has unsupported terminal outcome %q", outcome)
		}
		if err := round.TransitionStatus(RoundStatusFailed); err != nil {
			return err
		}
		if strings.TrimSpace(round.FailureReason) == "" {
			round.FailureReason = reviewAbstainReason(outcome)
		}
	}
	round.CurrentRunStatus = ""
	return nil
}

func reviewOutcomeMatchesVerdict(outcome, verdict string) bool {
	switch outcome {
	case "accepted":
		return verdict == "ready" || verdict == "ready_with_notes"
	case "changes-requested":
		return verdict == "needs_work"
	case "inconclusive":
		return verdict == "not_assessable"
	default:
		return false
	}
}

func applyReviewHandoff(round *Round, handoff reviewHandoff) {
	round.Classification = strings.TrimSpace(handoff.Verdict)
	round.AgentAssessment = strings.TrimSpace(handoff.AgentAssessment)
	round.RegressionIntroduced = handoff.RegressionIntroduced
	if len(handoff.Evidence) > 0 {
		round.Evidence = handoff.Evidence
	}
	if handoff.CriterionVerdicts != nil {
		round.CriterionVerdicts = handoff.CriterionVerdicts
	}
	if round.Evidence == nil {
		round.Evidence = []EvidenceItem{}
	}
	if len(handoff.ImprovementSuggestions) > 0 {
		round.ImprovementSuggestions = handoff.ImprovementSuggestions
	}
	if len(handoff.Notes) > 0 {
		round.Notes = handoff.Notes
	}
	if handoff.Disposition != nil {
		round.Disposition = handoff.Disposition
	}
}

func isReviewSuccessOutcome(outcome string) bool {
	return outcome == "accepted" || outcome == "changes-requested" || outcome == "inconclusive"
}

func reviewAbstainReason(outcome string) string {
	if outcome == "failed" {
		return "review round failed"
	}
	return "review agent could not derive an honest verdict; round abstained to operator attention"
}

func FindGatheringRoundByRunID(itemDir, runID string) (*Round, error) {
	rounds, err := readRounds(itemDir)
	if err != nil {
		return nil, err
	}
	var fallback *Round
	for i := range rounds {
		round := rounds[i]
		if runID != "" && round.RunID == runID {
			return &round, nil
		}
		if round.Status == RoundStatusGathering && (fallback == nil || round.RoundNum > fallback.RoundNum) {
			fallback = &round
		}
	}
	if runID != "" {
		return nil, nil
	}
	return fallback, nil
}
