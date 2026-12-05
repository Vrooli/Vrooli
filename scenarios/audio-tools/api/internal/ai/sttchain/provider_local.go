package sttchain

import (
	"context"
	"fmt"
	"math"

	"audio-tools/internal/modelcatalog"
	voice "audio-tools/internal/stt/pipeline"
	"audio-tools/internal/stt/whisperinfo"

	"github.com/vrooli/api-core/schedule"
)

// LocalProvider is the Whisper chain provider. The shared BatchProvider owns
// tier identity, strategy traits, result provenance, timing, and language
// fallback; this wrapper keeps the legacy constructor and read-only health
// method while Whisper-specific request/result conversion lives in the
// whisperBatchBackend.
type LocalProvider struct {
	BatchProvider
	whisper *whisperBatchBackend
}

// NewLocalProvider constructs a Local STT provider with the system clock and
// the env-backed whisperinfo.EnvClient.
func NewLocalProvider(svc *voice.WhisperTranscriber) *LocalProvider {
	return NewLocalProviderWith(svc, nil, nil)
}

// NewLocalProviderWith constructs a LocalProvider with a custom clock and
// (optional) custom info client. Either may be nil to use defaults.
func NewLocalProviderWith(svc *voice.WhisperTranscriber, clk schedule.Clock, info whisperinfo.Client) *LocalProvider {
	if clk == nil {
		clk = schedule.System()
	}
	if info == nil {
		info = whisperinfo.New()
	}
	backend := &whisperBatchBackend{svc: svc, info: info}
	return &LocalProvider{
		BatchProvider: *NewBatchProvider("whisper-local", backend, clk),
		whisper:       backend,
	}
}

// Model reports the configured sidecar model used to select explicit routes.
// Successful managed results resolve their model from the verified artifact.
func (p *LocalProvider) Model() string {
	if p == nil || p.whisper == nil {
		return whisperinfo.ModelUnknown
	}
	return p.whisper.Model()
}

// whisperBatchBackend adapts the Whisper service's richer pipeline response
// into the shared batch result contract. It deliberately retains Whisper's
// recovery-capable availability probe and its distinct observational probe.
type whisperBatchBackend struct {
	svc  *voice.WhisperTranscriber
	info whisperinfo.Client
}

// Whisper word alignment can occasionally attach a long silence or neighboring
// speech to one token. Five seconds is a conservative ceiling for one dictated
// word; exceeding it invalidates the full timed sequence but not lexical text.
const maxWhisperWordSpanSeconds = 5.0

func (b *whisperBatchBackend) IsAvailable(ctx context.Context) bool {
	return b != nil && b.svc != nil && b.svc.EnsureWhisperAvailable(ctx)
}

func (b *whisperBatchBackend) IsServiceable(ctx context.Context) bool {
	return b != nil && b.svc != nil && b.svc.WhisperAvailable(ctx)
}

func (b *whisperBatchBackend) Model() string {
	if b == nil || b.info == nil {
		return whisperinfo.ModelUnknown
	}
	return b.info.CurrentModel().ModelID
}

func (b *whisperBatchBackend) Transcribe(ctx context.Context, req Request) (BatchResult, error) {
	if b == nil || b.svc == nil {
		return BatchResult{}, fmt.Errorf("audio-tools/sttchain: local provider not configured")
	}
	transcription, err := b.svc.Transcribe(ctx, req.Audio, req.Format, req.Language, req.InitialPrompt, req.VADFilter)
	if err != nil {
		return BatchResult{}, err
	}
	result := BatchResult{
		Text: transcription.Text, DetectedLanguage: req.Language,
		DurationSeconds: transcription.DecodedDurationSeconds,
	}
	if identity := transcription.ManagedWhisper; identity != nil {
		result.ManagedWhisper = identity
		result.ModelID = whisperinfo.ModelUnknown
		for _, model := range modelcatalog.Default().ByProvider("whisper-stt") {
			if model.Artifact != nil && model.Artifact.Resource == "whisper" && model.Artifact.Name == identity.SelectedModelArtifact {
				result.ModelID = model.ID
				break
			}
		}
		if req.Model != "" && req.Model != result.ModelID {
			return BatchResult{}, fmt.Errorf("%w: selected Whisper artifact does not match %q", ErrUnaryModelUnavailable, req.Model)
		}
	}
	if transcription.HasConfidence {
		result.Confidence = &Confidence{NoSpeechProb: transcription.NoSpeechProb, AvgLogProb: transcription.AvgLogProb}
	}
	if len(transcription.Words) > 0 && whisperWordGeometryValid(transcription) {
		result.Words = make([]TimedWord, len(transcription.Words))
		for i, word := range transcription.Words {
			result.Words[i] = TimedWord{Word: word.Word, Start: word.Start, End: word.End, Prob: word.Prob}
		}
	}
	return result, nil
}

// Captions need a complete timing sequence. Withhold a suspect sequence
// while retaining the original transcript and confidence.
func whisperWordGeometryValid(result voice.TranscriptionResult) bool {
	duration := result.DecodedDurationSeconds
	if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return false
	}
	previousStart := 0.0
	for _, word := range result.Words {
		if math.IsNaN(word.Start) || math.IsNaN(word.End) ||
			word.Start < previousStart || word.End < word.Start || word.End > duration ||
			word.End-word.Start > maxWhisperWordSpanSeconds {
			return false
		}
		previousStart = word.Start
	}
	return true
}

var (
	_ BatchBackend = (*whisperBatchBackend)(nil)
	_ Provider     = (*LocalProvider)(nil)
)
