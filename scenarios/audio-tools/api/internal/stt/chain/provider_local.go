package sttchain

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	voice "audio-tools/internal/stt/pipeline"
	"audio-tools/internal/stt/whisperinfo"

	"audio-tools/internal/catalog"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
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

// Model prefers the live worker selection over startup configuration.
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
	if identity := b.svc.LiveWhisperIdentity(); identity != nil {
		return whisperArtifactModel(identity.SelectedModelArtifact)
	}
	return b.info.CurrentModel().ModelID
}

// A managed worker may change between turns. Every preview and committed
// segment within a turn must come from the same admitted launch.
type managedWhisperTurn struct {
	Provider
	identity activityedge.WhisperInferenceIdentity
}

func (p managedWhisperTurn) Model() string {
	return whisperArtifactModel(p.identity.SelectedModelArtifact)
}

func (p managedWhisperTurn) Transcribe(ctx context.Context, req Request) (*Result, error) {
	res, err := p.Provider.Transcribe(activityedge.WithWhisperLaunch(ctx, p.identity), req)
	if err != nil {
		return nil, err
	}
	if res == nil || res.ManagedWhisper == nil || !res.ManagedWhisper.SameLaunch(p.identity) {
		return nil, activityedge.ErrWhisperInferenceIdentity
	}
	return res, nil
}

func whisperArtifactModel(artifact string) string {
	for _, m := range catalog.DefaultModels().ByProvider("whisper-stt") {
		if m.Artifact != nil && m.Artifact.Resource == "whisper" && m.Artifact.Name == artifact {
			return m.ID
		}
	}
	return whisperinfo.ModelUnknown
}

// acceptsModel checks the active local declaration before consulting the worker.
func (p *LocalProvider) acceptsModel(id string) bool {
	if p == nil || id == "" || id == whisperinfo.ModelUnknown {
		return false
	}
	m, ok := catalog.DefaultModels().ByID(id)
	if !ok || m.Runtime != "whisper.cpp" {
		return false
	}
	for _, pid := range m.ProviderIDs {
		if provider, ok := catalog.ByID(pid); ok && provider.Status == catalog.StatusActive && provider.Tier == catalog.TierLocal {
			return p.Model() == id
		}
	}
	return false
}

func (b *whisperBatchBackend) Transcribe(ctx context.Context, req Request) (BatchResult, error) {
	if b == nil || b.svc == nil {
		return BatchResult{}, fmt.Errorf("audio-tools/sttchain: local provider not configured")
	}
	transcription, err := b.svc.Transcribe(ctx, req.Audio, req.Format, req.Language, req.InitialPrompt, req.VADFilter)
	if err != nil {
		return BatchResult{}, err
	}
	if base := req.PromptWithoutHistory; base != nil && *base != req.InitialPrompt && voice.NeedsContextRetry(transcription.Text) {
		// A unary request may first learn its launch from this response.
		if transcription.ManagedWhisper != nil {
			ctx = activityedge.WithWhisperLaunch(ctx, *transcription.ManagedWhisper)
		}
		retry, retryErr := b.svc.Transcribe(ctx, req.Audio, req.Format, req.Language, *base, req.VADFilter)
		if ctx.Err() != nil {
			return BatchResult{}, ctx.Err()
		}
		if errors.Is(retryErr, activityedge.ErrWhisperInferenceIdentity) {
			return BatchResult{}, retryErr
		}
		if retryErr == nil && voice.UsableContextRetry(retry.Text) {
			transcription = retry
		}
	}
	result := BatchResult{
		Text: transcription.Text, DetectedLanguage: req.Language,
		DurationSeconds:    transcription.DecodedDurationSeconds,
		WordTimingsPartial: transcription.WordTimingsPartial,
	}
	if identity := transcription.ManagedWhisper; identity != nil {
		result.ManagedWhisper = identity
		result.ModelID = whisperArtifactModel(identity.SelectedModelArtifact)
		if req.Model != "" && req.Model != result.ModelID {
			return BatchResult{}, fmt.Errorf("%w: selected Whisper artifact does not match %q", ErrUnaryModelUnavailable, req.Model)
		}
	}
	if transcription.HasConfidence {
		result.Confidence = &Confidence{NoSpeechProb: transcription.NoSpeechProb, AvgLogProb: transcription.AvgLogProb}
	}
	if len(transcription.Words) > 0 {
		words, partial := validWhisperWordGeometry(transcription)
		result.WordTimingsPartial = partial || transcription.WordTimingsPartial
		if result.WordTimingsPartial {
			result.PartialWords = words
		} else {
			result.Words = words
		}
	}
	return result, nil
}

// Keep individually valid timings for diagnostic and diarization use, while
// withholding malformed entries. Callers must honor the partial flag.
func validWhisperWordGeometry(result voice.TranscriptionResult) ([]TimedWord, bool) {
	duration := result.DecodedDurationSeconds
	if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return nil, len(result.Words) > 0
	}
	// whisper.cpp reports token fragments (including punctuation) in words.
	// OverlapAgree advances by whitespace-delimited transcript words. Require
	// exact spelling before mapping any timestamp to that coordinate system.
	fields := strings.Fields(result.Text)
	words := make([]TimedWord, 0, len(fields))
	pieces := result.Words
	previousEnd := 0.0
	partial := result.WordTimingsPartial
	for _, field := range fields {
		remaining := field
		var word TimedWord
		valid := true
		for remaining != "" {
			if len(pieces) == 0 {
				return words, true
			}
			piece := pieces[0]
			pieces = pieces[1:]
			token := strings.TrimSpace(piece.Word)
			if token == "" || !strings.HasPrefix(remaining, token) {
				return words, true
			}
			if remaining == field {
				word = TimedWord{Word: piece.Word, Start: piece.Start, Prob: piece.Prob}
				if token != field {
					word.Word = piece.Word[:strings.Index(piece.Word, token)] + field
				}
			} else {
				if !strings.HasPrefix(piece.Word, token) {
					return words, true
				}
				// Retain the weakest component as a conservative confidence signal.
				word.Prob = math.Min(word.Prob, piece.Prob)
				if piece.Start < word.End {
					valid = false
				}
			}
			if !(piece.Start >= previousEnd && piece.End >= piece.Start && piece.End <= duration) {
				valid = false
			}
			word.End = piece.End
			remaining = remaining[len(token):]
		}
		if !valid || word.End-word.Start > maxWhisperWordSpanSeconds {
			partial = true
			continue
		}
		words = append(words, word)
		previousEnd = word.End
	}
	partial = partial || len(pieces) != 0
	return words, partial
}

var (
	_ BatchBackend = (*whisperBatchBackend)(nil)
	_ Provider     = (*LocalProvider)(nil)
)
