package pipeline

// SessionSpeakerState folds the per-segment speaker decisions of ONE streaming
// session into a stable verdict. A single VAD segment is short and noisy, so
// deciding identity segment-by-segment makes the verdict swing mid-utterance.
// Instead this accumulates evidence:
//
//   - Undetermined segments (verification did not apply, or the resource judged
//     the segment to carry too little voiced audio) are ignored — they never
//     move the estimate and never cause a rejection.
//   - Applied segments update an exponential moving average of the score and
//     accrue voiced seconds.
//   - No rejection happens until at least MinDecisionSeconds of voiced audio has
//     accrued (the warm-up window), so a short first utterance is never falsely
//     rejected. After warm-up, filter mode rejects when the smoothed score is
//     below threshold; advisory mode never rejects.
//
// It is constructed once per session (see currentSpeakerStages) and mutated
// from the single egress goroutine, so it needs no internal locking.
type SessionSpeakerState struct {
	mode               string
	threshold          float64
	alpha              float64
	minDecisionSeconds float64

	accruedVoiced float64
	emaScore      float64
	haveEMA       bool
}

// NewSessionSpeakerState builds the per-session accumulator, applying defaults
// for any zero tuning value.
func NewSessionSpeakerState(cfg SpeakerConfig) *SessionSpeakerState {
	alpha := cfg.ScoreSmoothing
	if alpha <= 0 || alpha > 1 {
		alpha = DefaultScoreSmoothing
	}
	minDecision := cfg.MinDecisionSeconds
	if minDecision <= 0 {
		minDecision = DefaultMinDecisionSeconds
	}
	return &SessionSpeakerState{
		mode:               cfg.Mode,
		threshold:          cfg.Threshold,
		alpha:              alpha,
		minDecisionSeconds: minDecision,
	}
}

// SessionSpeakerResult captures the branch that made the decision. Phase
// describes session policy, not whether this segment matched an enrollment.
type SessionSpeakerResult struct {
	Allowed            bool
	Score              float64
	Phase              string
	Reason             string
	AccruedSeconds     float64
	MinDecisionSeconds float64
}

func (s *SessionSpeakerState) Observe(d SpeakerDecision) SessionSpeakerResult {
	result := func(phase string, allowed bool, reason string) SessionSpeakerResult {
		score := s.emaScore
		if !s.haveEMA {
			score = d.Score
		}
		return SessionSpeakerResult{
			Allowed: allowed, Score: score, Phase: phase, Reason: reason,
			AccruedSeconds: s.accruedVoiced, MinDecisionSeconds: s.minDecisionSeconds,
		}
	}
	if !d.Applied || !d.Sufficient {
		if !d.Allowed && d.ErrorMessage != "" {
			return result("unavailable", false, d.ErrorMessage)
		}
		if !d.Sufficient {
			return result("insufficient", true, "")
		}
		return result("unavailable", true, "")
	}

	if s.haveEMA {
		s.emaScore = s.alpha*d.Score + (1-s.alpha)*s.emaScore
	} else {
		s.emaScore = d.Score
		s.haveEMA = true
	}
	s.accruedVoiced += d.VoicedSeconds

	switch {
	case s.mode == "advisory":
		return result("advisory", true, "")
	case s.accruedVoiced < s.minDecisionSeconds:
		return result("warmup", true, "")
	case s.emaScore >= s.threshold:
		return result("filter", true, "")
	default:
		return result("filter", false, "speaker score below threshold over session")
	}
}
