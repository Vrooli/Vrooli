package egress

import (
	"context"

	"audio-tools/internal/stt/chain"
)

// SpeakerVerdict is the audio-domain outcome for one segment: did the active
// speaker-isolation method allow it, and why. It is the seam's return shape so
// the egress package does not depend on the pipeline's richer SpeakerDecision.
type SpeakerVerdict struct {
	// Allowed reports whether the segment may be emitted. The isolation
	// implementation already applies mode semantics (advisory always allows;
	// filter rejects a non-match; fallback-without-verification allows when
	// verification could not run).
	Allowed bool
	// Reason explains a rejection (surfaced on the speaker-rejection event).
	Reason string
	// FallbackUsed records an allowance without verification or without
	// requested extraction. Applied refers only to the verifier.
	FallbackUsed bool
	// Applied is true only when the verifier actually evaluated usable audio.
	// An allowed result can still be degraded when policy intentionally allows
	// emission without a verification decision.
	Applied bool
	// InsufficientSpeech requires an explicit verdict on voiced duration.
	// An unavailable verifier supplies no such evidence.
	InsufficientSpeech bool
	// Matched requires positive evidence for this segment. Advisory permission
	// or a warm-up allowance alone cannot release a suppressed phrase.
	Matched bool
	// Score is the best cosine-similarity the active profiles produced for this
	// segment (0 when verification could not run). Threshold is the configured
	// match cutoff. Both are surfaced on the rejection event so the UI banner
	// can show the real "score X < threshold Y" instead of 0.00/0.00.
	Score     float64
	Threshold float64
}

// Policy distinguishes permission to emit during warm-up or advisory mode
// from positive identity evidence, for both uploads and streams.
func (v SpeakerVerdict) Policy() string {
	if !v.Allowed {
		return "rejected"
	}
	if v.Applied && v.Matched && !v.FallbackUsed {
		return "applied"
	}
	return "degraded"
}

// PolicyCause explains the final decision without interpreting error text,
// scores or permission to emit as proof of identity. A session veto still
// counts as a mismatch even if this span alone matched.
func (v SpeakerVerdict) PolicyCause() sttchain.SpeakerPolicyCause {
	switch {
	case v.InsufficientSpeech:
		return sttchain.SpeakerInsufficientSpeech
	case !v.Applied:
		return sttchain.SpeakerVerificationUnavailable
	case !v.Matched || !v.Allowed:
		return sttchain.SpeakerMismatch
	case v.FallbackUsed:
		return sttchain.SpeakerSeparationUnavailable
	default:
		return ""
	}
}

// SpeakerIsolation is the pluggable audio-domain identity check for the EGRESS
// gate: it can Emit/Drop/Reject a finished segment's text but cannot substitute
// audio. The manifest's active speakerIsolation method selects which
// implementation is wired ("verification" today). Swapping the method is a
// one-field manifest edit — callers never branch on the method name. Isolating
// the audio itself (target-speaker extraction) is the complementary INGRESS
// seam ingress.TargetExtractor, gated by config — not an egress method.
//
// seam: SpeakerIsolation is the audio-domain egress seam (SEAMS.md row
// "egress.SpeakerIsolation"). Production wires the verification adapter
// (internal/stt/pipeline) built from the live SpeakerConfig + the
// speaker-verification resource client; tests substitute a fake.
//
// Concurrency: the production adapter is STATEFUL per session (it accumulates a
// SessionSpeakerState across segments). That is safe without locking because
// the egress gate runs on a single goroutine per session (segmenter.runEgress
// consumes its input channel sequentially), so Evaluate is never called
// concurrently for the same session. One adapter is built per session.
type SpeakerIsolation interface {
	Evaluate(ctx context.Context, audio []byte) SpeakerVerdict
}

// MissingAudioPolicy lets an isolation implementation make the pinned policy
// explicit. Filter mode fails closed when a recognition span has no audio;
// advisory and deliberately configured fail-open modes emit a visible fallback.
type MissingAudioPolicy interface {
	AllowMissingAudio() bool
}

// SpeakerStage is the audio-domain egress stage. It runs the active
// SpeakerIsolation method against the segment's canonical-PCM audio and, when
// the segment is not allowed (a non-enrolled voice under filter mode), assigns
// a Reject outcome so the Segmenter emits a speaker-rejection event instead of
// the text. Missing audio requires either rejection or marked fallback.
type SpeakerStage struct {
	Isolation SpeakerIsolation
}

func (SpeakerStage) Name() string { return "speaker" }

func (s SpeakerStage) allowsUnmarkedText() bool { return s.Isolation == nil }

func (s SpeakerStage) allowsTextWithoutAudio() bool {
	if s.Isolation == nil {
		return true
	}
	policy, ok := s.Isolation.(MissingAudioPolicy)
	return ok && policy.AllowMissingAudio()
}

func (s SpeakerStage) Apply(ctx context.Context, in SegmentDecision) SegmentDecision {
	if s.Isolation == nil {
		return in
	}
	if len(in.Audio) == 0 {
		in.SpeakerPolicyCause = sttchain.SpeakerVerificationUnavailable
		if s.allowsTextWithoutAudio() {
			in.FallbackUsed = true
			in.SpeakerPolicy = "degraded"
			return in
		}
		in.Outcome = Reject
		in.Reason = "speaker verification required but recognition audio is unavailable"
		in.SpeakerPolicy = "rejected"
		return in
	}
	v := s.Isolation.Evaluate(ctx, in.Audio)
	in.Score = v.Score
	in.Threshold = v.Threshold
	v.FallbackUsed = v.FallbackUsed || (v.Allowed && in.FallbackUsed)
	in.FallbackUsed = v.FallbackUsed
	in.SpeakerPolicy = v.Policy()
	in.SpeakerPolicyCause = v.PolicyCause()
	if !v.Allowed {
		in.Outcome = Reject
		in.Reason = v.Reason
	}
	return in
}
