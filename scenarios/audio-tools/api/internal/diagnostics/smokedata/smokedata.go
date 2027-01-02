// Package smokedata embeds the canned inputs the diagnostics suite
// exercises every capability against. Smoke data lives server-side so the
// UI bundle stays slim and every operator runs the same payload.
package smokedata

import _ "embed"

//go:embed smoke.wav
var smokeWAV []byte

//go:embed smoke_text.txt
var smokeText string

//go:embed quality_speech.wav
var qualitySpeechWAV []byte

//go:embed quality_silence.wav
var qualitySilenceWAV []byte

// SmokeWAV returns the bundled ~1s 16 kHz mono PCM tone used by the
// STT and Transcode steps.
func SmokeWAV() []byte { return smokeWAV }

// SmokeText returns the canned summarization input used by the
// Summarize and TTS steps.
func SmokeText() string { return smokeText }

// QualitySpeechReference is the ground-truth transcript of the bundled
// quality_speech.wav clip. Kept beside the fixture so WER grading and the
// fixture audio can never drift apart silently.
const QualitySpeechReference = "the quick brown fox jumps"

// QualitySpeechWERThreshold is the pass ceiling for the clean-speech fixture's
// normalized WER. It is deliberately lenient: diagnostics grade a live model
// on a tiny clip, so the goal is catching gross transcription breakage
// (empty/garbage output), not benchmarking accuracy — full corpus grading is
// the Dictation Studio eval harness's job (decision D2). Documented in
// docs/reference/eval-harness.md.
const QualitySpeechWERThreshold = 0.34

// QualitySpeechWAV returns the bundled ~2s 16 kHz mono clean-speech clip
// ("The quick brown fox jumps.") the quality-smoke layer grades by WER. It
// is TTS-generated and trimmed.
func QualitySpeechWAV() []byte { return qualitySpeechWAV }

// QualitySilenceWAV returns the bundled ~1.2s 16 kHz mono digital-silence
// clip the quality-smoke layer uses for the no-speech hallucination safety
// gate: the user-facing transcript must be empty after the egress policy.
func QualitySilenceWAV() []byte { return qualitySilenceWAV }
