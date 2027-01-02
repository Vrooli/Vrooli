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

// Stages constructs one ordered policy for streaming and unary recognition.
// A registry restricts the configured stages to available capabilities.
// Without one, callers supply the signals and isolation implementation directly.
func Stages(r *catalog.EngineRegistry, engineID string, p EgressParams) []Stage {
	useConfidence := true
	if r != nil {
		engine, found := r.Engine(engineID)
		useConfidence = found && engine.Provides.HasConfidenceSignals()
		if _, method, ok := r.ActiveSpeakerMethod(); !ok || method.Status == "reserved" {
			p.SpeakerIsolation = nil
		}
	}
	var stages []Stage
	if p.HallucinationFilterEnabled {
		stages = append(stages, HallucinationStage{IsHallucination: p.IsHallucination})
	}
	if useConfidence {
		stages = append(stages, ConfidenceStage{
			NoSpeechThreshold: p.NoSpeechThreshold,
			LogProbThreshold:  p.LogProbThreshold,
		})
	}
	if p.SpeakerIsolation != nil {
		stages = append(stages, SpeakerStage{Isolation: p.SpeakerIsolation})
	}
	return stages
}
