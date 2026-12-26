package pipeline

import "testing"

func applied(score, voiced float64) SpeakerDecision {
	return SpeakerDecision{Applied: true, Sufficient: true, Score: score, VoicedSeconds: voiced}
}

func TestSessionSpeakerState_WarmupNeverRejects(t *testing.T) {
	s := NewSessionSpeakerState(SpeakerConfig{Mode: "filter", Threshold: 0.5, MinDecisionSeconds: 5.0, ScoreSmoothing: 1.0})
	// 4s of low-scoring audio is still under the 5s warm-up window.
	got := s.Observe(applied(0.1, 4.0))
	if !got.Allowed {
		t.Fatalf("warm-up must allow")
	}
}

func TestSessionSpeakerState_RejectsAfterWarmup(t *testing.T) {
	// alpha=1 makes the EMA equal the latest score, isolating the warm-up logic.
	s := NewSessionSpeakerState(SpeakerConfig{Mode: "filter", Threshold: 0.5, MinDecisionSeconds: 3.0, ScoreSmoothing: 1.0})
	if !s.Observe(applied(0.1, 2.0)).Allowed {
		t.Fatalf("first 2s segment is warm-up, must allow")
	}
	got := s.Observe(applied(0.1, 2.0)) // accrued 4s >= 3s
	if got.Allowed {
		t.Fatalf("post-warmup low score must reject")
	}
	if got.Score >= 0.5 {
		t.Fatalf("smoothed score should be below threshold, got %v", got.Score)
	}
	if got.Reason == "" {
		t.Fatalf("rejection must carry a reason")
	}
}

func TestSessionSpeakerState_AllowsHighScoreAfterWarmup(t *testing.T) {
	s := NewSessionSpeakerState(SpeakerConfig{Mode: "filter", Threshold: 0.5, MinDecisionSeconds: 1.0, ScoreSmoothing: 1.0})
	got := s.Observe(applied(0.9, 2.0))
	if !got.Allowed {
		t.Fatalf("high score past warm-up must allow")
	}
	if got.Score < 0.5 {
		t.Fatalf("expected high smoothed score, got %v", got.Score)
	}
}

func TestSessionSpeakerState_InsufficientIgnored(t *testing.T) {
	s := NewSessionSpeakerState(SpeakerConfig{Mode: "filter", Threshold: 0.5, MinDecisionSeconds: 1.0, ScoreSmoothing: 1.0})
	// An insufficient segment must not accrue voiced time or move the EMA.
	got := s.Observe(SpeakerDecision{Applied: false, Sufficient: false, Score: 0.0, VoicedSeconds: 0.3})
	if !got.Allowed {
		t.Fatalf("insufficient segment must allow")
	}
	if s.haveEMA {
		t.Fatalf("insufficient segment must not become evidence")
	}
	if s.accruedVoiced != 0 {
		t.Fatalf("insufficient segment must not accrue voiced seconds, got %v", s.accruedVoiced)
	}
}

func TestSessionSpeakerState_UnavailableVerifierFailsClosed(t *testing.T) {
	s := NewSessionSpeakerState(SpeakerConfig{Mode: "filter", Threshold: 0.5})
	got := s.Observe(SpeakerDecision{
		Enabled:      true,
		Allowed:      false,
		Sufficient:   true,
		ErrorMessage: "speaker verification resource is not configured",
	})
	if got.Allowed {
		t.Fatal("unavailable verifier must reject when fallback is disabled")
	}
	if got.Reason == "" {
		t.Fatal("fail-closed decision must preserve a rejection reason")
	}
}

func TestSessionSpeakerState_AdvisoryNeverRejects(t *testing.T) {
	s := NewSessionSpeakerState(SpeakerConfig{Mode: "advisory", Threshold: 0.9, MinDecisionSeconds: 0.1, ScoreSmoothing: 1.0})
	got := s.Observe(applied(0.01, 5.0))
	if !got.Allowed {
		t.Fatalf("advisory must always allow")
	}
}

func TestSessionSpeakerState_EMASmoothsAcrossSegments(t *testing.T) {
	s := NewSessionSpeakerState(SpeakerConfig{Mode: "advisory", Threshold: 0.5, MinDecisionSeconds: 0.1, ScoreSmoothing: 0.5})
	s.Observe(applied(1.0, 1.0))        // seed EMA = 1.0
	got := s.Observe(applied(0.0, 1.0)) // EMA = 0.5*0 + 0.5*1.0 = 0.5
	if got.Score < 0.49 || got.Score > 0.51 {
		t.Fatalf("expected smoothed EMA ~0.5, got %v", got.Score)
	}
}

func TestSessionSpeakerState_DefaultsApplied(t *testing.T) {
	s := NewSessionSpeakerState(SpeakerConfig{Mode: "filter", Threshold: 0.5})
	if s.alpha != DefaultScoreSmoothing {
		t.Fatalf("expected default alpha %v, got %v", DefaultScoreSmoothing, s.alpha)
	}
	if s.minDecisionSeconds != DefaultMinDecisionSeconds {
		t.Fatalf("expected default min-decision %v, got %v", DefaultMinDecisionSeconds, s.minDecisionSeconds)
	}
}

func TestSessionSpeakerPhaseTracksOnlyAppliedEvidence(t *testing.T) {
	s := NewSessionSpeakerState(SpeakerConfig{Mode: "filter", Threshold: .4})
	for _, tc := range []struct {
		decision SpeakerDecision
		phase    string
		seconds  float64
		allow    bool
	}{
		{applied(.118, 2.875), "warmup", 2.875, true},
		{SpeakerDecision{Allowed: true, VoicedSeconds: 1}, "insufficient", 2.875, true},
		{SpeakerDecision{Allowed: true, Sufficient: true, ErrorMessage: "offline"}, "unavailable", 2.875, true},
		{applied(.118, .125), "filter", 3, false},
	} {
		got := s.Observe(tc.decision)
		if got.Phase != tc.phase || got.Allowed != tc.allow || got.AccruedSeconds != tc.seconds || got.MinDecisionSeconds != 3 {
			t.Fatalf("unexpected session result %+v", got)
		}
	}
}
