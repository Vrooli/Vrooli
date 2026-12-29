// Package egress is the post-recognition gate for streaming STT: the
// single seam every segment passes through after a strategy produces it
// and before it reaches the wire. It mirrors the audioformat substrate's
// ingress point (one canonical-PCM decode at the Segmenter) with a
// symmetric egress point — one place where quality, confidence, and
// speaker-identity checks live, instead of being scattered across (or
// missing from) each strategy.
//
// The Segmenter constructs one Gate per session from the active engine's
// capability manifest + the resolved StreamConfig, then runs every
// SegmentEvent through it. Strategies never call the Gate directly — they
// emit candidate segments and the Segmenter's interceptor applies the Gate.
package egress

import (
	"context"

	"audio-tools/internal/stt/chain"
)

// Outcome is the terminal disposition a Gate assigns to a candidate segment.
type Outcome string

const (
	// Emit forwards the segment to the wire unchanged.
	Emit Outcome = "emit"
	// Drop suppresses the segment entirely: no wire event, and it is
	// excluded from the reconstructed final transcript. Used by the
	// quality stages (hallucination phrase filter, low-confidence).
	Drop Outcome = "drop"
	// Review never commits text. All remaining stages must approve the candidate.
	Review Outcome = "review"
	// Reject suppresses the segment's text but signals an explicit
	// rejection to the consumer (the Segmenter emits a
	// StreamEventSpeakerRejection). Used by the audio-domain speaker stage.
	Reject Outcome = "reject"
)

// SegmentDecision is the unit a Gate processes: one candidate segment plus
// the signals the ordered stages consult. A stage reads the candidate and
// may assign a terminal Outcome (Drop/Reject) with a Reason; once a stage
// goes terminal, later stages are skipped.
//
// The three signal domains map to the three field groups: Text (text
// domain — phrase filter), Confidence (signal domain — no_speech/logprob),
// Audio (audio domain — speaker identity).
type SegmentDecision struct {
	ReviewablePhrase bool
	pendingReview    bool
	Text             string
	Language         string
	Confidence       *sttchain.Confidence
	Audio            []byte

	Outcome Outcome
	Reason  string
	// FallbackUsed records fallback to mixed audio after extraction failed
	// or an allowance without verification. A subsequent voice match alone
	// cannot clear an extraction failure.
	FallbackUsed bool
	// Score / Threshold are stamped by the speaker stage from the isolation
	// verdict so the rejection event can carry the real similarity numbers to
	// the UI banner. Gate-only — stripped before the segment reaches the wire.
	Score     float64
	Threshold float64
	// SpeakerPolicy is the explicit per-segment verification outcome. It is
	// empty when speaker policy was not requested.
	SpeakerPolicy      string
	SpeakerPolicyCause sttchain.SpeakerPolicyCause
}

// Stage is one ordered post-recognition check. A stage is pure with respect
// to session state: every per-segment input arrives on the SegmentDecision.
//
// seam: Stage is the egress post-recognition stage seam (SEAMS.md row
// "egress.Stage"). Production wires the hallucination / confidence /
// speaker stages built from the engine manifest + StreamConfig; tests
// substitute fakes from internal/stt/egress/mocks.
type Stage interface {
	Name() string
	Apply(ctx context.Context, in SegmentDecision) SegmentDecision
}

// Gate runs an ordered list of stages over a candidate segment. A Gate with
// no stages is the identity gate (every segment emits unchanged).
type Gate struct {
	stages []Stage
}

// NewGate constructs a Gate from an ordered stage list.
func NewGate(stages ...Stage) *Gate {
	return &Gate{stages: stages}
}

// Stages reports the ordered stage names — for telemetry and tests.
func (g *Gate) Stages() []string {
	if g == nil {
		return nil
	}
	names := make([]string, 0, len(g.stages))
	for _, s := range g.stages {
		names = append(names, s.Name())
	}
	return names
}

// AllowsUnmarkedText reports whether a preview or provider final can be
// published without a per-segment decision. Even a permitted fallback must
// retain its speaker policy so direct consumers can withhold unverified words.
func (g *Gate) AllowsUnmarkedText() bool {
	if g == nil {
		return true
	}
	for _, stage := range g.stages {
		if policy, ok := stage.(interface{ allowsUnmarkedText() bool }); ok && !policy.allowsUnmarkedText() {
			return false
		}
	}
	return true
}

// Apply runs the candidate through every stage in order, stopping at the
// first stage that assigns a terminal (non-Emit) outcome. A nil Gate and a
// stage-less Gate both emit every segment.
func (g *Gate) Apply(ctx context.Context, in SegmentDecision) SegmentDecision {
	d := in
	d.Outcome = Emit
	d.pendingReview = false
	if g == nil {
		return d
	}
	for _, s := range g.stages {
		d = s.Apply(ctx, d)
		if d.Outcome != Emit {
			return d
		}
	}
	if d.pendingReview {
		d.Outcome = Review
		if d.FallbackUsed || (d.SpeakerPolicy != "" && d.SpeakerPolicy != "applied") {
			// An empty final alone triggers whole-turn replay in the browser.
			// Surface the identity decision so recovery cannot undo it.
			d.Outcome = Reject
			d.Reason = "speaker identity unconfirmed for phrase review"
		}
	}
	return d
}
