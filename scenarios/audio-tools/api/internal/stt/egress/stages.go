package egress

import "audio-tools/internal/catalog"

// EgressParams carries the operator tunables the manifest-derived egress
// stages read. The Segmenter builds it from the resolved StreamConfig +
// pipeline.IsWhisperHallucination.
type EgressParams struct {
	HallucinationFilterEnabled bool
	NoSpeechThreshold          float64
	LogProbThreshold           float64
	IsHallucination            func(string) bool
	// SpeakerIsolation is the active audio-domain identity check, built by the
	// Segmenter from the live SpeakerConfig + resource client. nil omits the
	// audio-domain stage (speaker isolation disabled / off / no resource).
	SpeakerIsolation SpeakerIsolation
}

// EgressStages derives the ordered post-recognition stage list for an engine.
// The stage SET is manifest-derived (capability-gated); the stage TUNABLES come
// from EgressParams. The signal-domain stage is added only when the engine
// declares confidence signals, so a native-streaming engine that reports none
// skips it gracefully. The text-domain stage is engine-agnostic but operator-
// toggleable.
//
// Phase 4 adds the audio-domain speaker stage here, gated on
// ActiveSpeakerMethod + the engine being non-streaming-identity-blind.
func Stages(r *catalog.EngineRegistry, engineID string, p EgressParams) []Stage {
	var stages []Stage
	if p.HallucinationFilterEnabled {
		stages = append(stages, HallucinationStage{IsHallucination: p.IsHallucination})
	}
	if e, ok := r.Engine(engineID); ok && e.Provides.HasConfidenceSignals() {
		stages = append(stages, ConfidenceStage{
			NoSpeechThreshold: p.NoSpeechThreshold,
			LogProbThreshold:  p.LogProbThreshold,
		})
	}
	// Audio-domain speaker stage runs last (after text + signal domains). It is
	// added only when the manifest declares a non-reserved active isolation
	// method AND the Segmenter supplied a live isolation — engine-independent
	// (operates on audio, not transcript), so every engine that carries segment
	// PCM gets it. The method itself is manifest-selected; swapping it is a
	// one-field manifest edit.
	if p.SpeakerIsolation != nil {
		if _, m, ok := r.ActiveSpeakerMethod(); ok && m.Status != "reserved" {
			stages = append(stages, SpeakerStage{Isolation: p.SpeakerIsolation})
		}
	}
	return stages
}

