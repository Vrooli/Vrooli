package sttchain_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"

	"audio-tools/internal/stt/chain"
)

func TestBatchProviderRejectsMissingConfiguration(t *testing.T) {
	provider := sttchain.NewBatchProvider("", nil, nil)
	_, err := provider.Transcribe(context.Background(), sttchain.Request{})
	require.ErrorContains(t, err, "not configured")
	require.False(t, provider.IsAvailable(context.Background()))
}

type batchBackendStub struct {
	available   bool
	serviceable bool
	model       string
	result      sttchain.BatchResult
	err         error
	calls       int
	clock       *scheduletest.FakeClock
}

type healthOnlyBackend struct{}

func (*healthOnlyBackend) IsAvailable(context.Context) bool { return true }
func (*healthOnlyBackend) Model() string                    { return "model" }
func (*healthOnlyBackend) Transcribe(context.Context, sttchain.Request) (sttchain.BatchResult, error) {
	return sttchain.BatchResult{}, nil
}

func (b *batchBackendStub) IsAvailable(context.Context) bool   { return b.available }
func (b *batchBackendStub) IsServiceable(context.Context) bool { return b.serviceable }
func (b *batchBackendStub) Model() string                      { return b.model }
func (b *batchBackendStub) Transcribe(_ context.Context, _ sttchain.Request) (sttchain.BatchResult, error) {
	b.calls++
	if b.clock != nil {
		b.clock.Advance(40 * time.Millisecond)
	}
	return b.result, b.err
}

func TestBatchProviderReportsLocalIdentityAndCapabilities(t *testing.T) {
	backend := &batchBackendStub{available: true, serviceable: true, model: "test/model"}
	provider := sttchain.NewBatchProvider(" test-provider ", backend, nil)
	require.Equal(t, sttchain.TierLocal, provider.Type())
	require.Equal(t, "test/model", provider.Model())
	require.True(t, provider.IsAvailable(context.Background()))
	require.True(t, provider.IsServiceable(context.Background()))
	backend.available = false
	backend.serviceable = false
	require.False(t, provider.IsAvailable(context.Background()))
	require.False(t, provider.IsServiceable(context.Background()))
	noObserver := sttchain.NewBatchProvider("other", &healthOnlyBackend{}, nil)
	require.False(t, noObserver.IsServiceable(context.Background()), "read-only health fails closed when a backend has no serviceability contract")

	traits := provider.Traits()
	require.True(t, traits.Batch)
	require.False(t, traits.Stream)
	require.False(t, traits.BackendAcknowledgements)
	require.ElementsMatch(t, []sttchain.StrategyKind{
		sttchain.StrategyVADSegment,
		sttchain.StrategyOverlapAgree,
		sttchain.StrategyBuffered,
	}, traits.Strategies)
	require.False(t, traits.Supports(sttchain.StrategyPassthrough))
	stream, err := provider.TranscribeStreaming(context.Background(), sttchain.StreamStart{}, nil)
	require.NoError(t, err)
	require.Nil(t, stream, "batch-only provider must decline native streaming")
}

func TestBatchProviderMapsBackendResultAndPreservesTiming(t *testing.T) {
	clock := scheduletest.New(time.Unix(1000, 0))
	backend := &batchBackendStub{
		available: true,
		model:     "vendor/model-revision",
		result: sttchain.BatchResult{
			Text: "transcribed words", DetectedLanguage: "fr",
			Words:      []sttchain.TimedWord{{Word: "transcribed", Start: 0.1, End: 0.7}},
			Confidence: &sttchain.Confidence{NoSpeechProb: 0.02, AvgLogProb: -0.1},
		},
		clock: clock,
	}
	provider := sttchain.NewBatchProvider("batch-provider", backend, clock)
	result, err := provider.Transcribe(context.Background(), sttchain.Request{Language: "en"})
	require.NoError(t, err)
	require.Equal(t, "transcribed words", result.Text)
	require.Equal(t, "fr", result.DetectedLanguage, "backend language detection takes precedence over the request hint")
	require.Equal(t, sttchain.TierLocal, result.Tier)
	require.Equal(t, "batch-provider", result.ProviderID)
	require.Equal(t, "vendor/model-revision", result.ModelID)
	require.Equal(t, 40*time.Millisecond, result.Latency)
	require.Equal(t, backend.result.Words, result.Words)
	require.Equal(t, backend.result.Confidence, result.Confidence)
	backend.result.Words[0].Word = "mutated"
	require.Equal(t, "transcribed", result.Words[0].Word, "word slices must not alias backend-owned buffers")

	backend.result.DetectedLanguage = ""
	backend.result.Words = nil
	fallback, err := provider.Transcribe(context.Background(), sttchain.Request{Language: "de"})
	require.NoError(t, err)
	require.Equal(t, "de", fallback.DetectedLanguage, "request language is retained when backend detection is absent")
	require.Nil(t, fallback.Words)
	require.Equal(t, 2, backend.calls)
}

func TestBatchProviderNormalizesTranscriptWhitespace(t *testing.T) {
	backend := &batchBackendStub{
		available: true,
		model:     "vendor/model",
		result: sttchain.BatchResult{
			Text: " first segment\n second segment,\n third segment.\n",
		},
	}
	provider := sttchain.NewBatchProvider("batch-provider", backend, nil)
	result, err := provider.Transcribe(context.Background(), sttchain.Request{Language: "en"})
	require.NoError(t, err)
	require.Equal(t, "first segment second segment, third segment.", result.Text)
}

func TestBatchProviderReturnsBackendErrorsAndRejectsInvalidConfiguration(t *testing.T) {
	wantErr := errors.New("backend failure")
	backend := &batchBackendStub{model: "model", err: wantErr}
	provider := sttchain.NewBatchProvider("provider", backend, nil)
	_, err := provider.Transcribe(context.Background(), sttchain.Request{})
	require.ErrorIs(t, err, wantErr)

	missingBackend := sttchain.NewBatchProvider("provider", nil, nil)
	_, err = missingBackend.Transcribe(context.Background(), sttchain.Request{})
	require.ErrorContains(t, err, "not configured")
	missingID := sttchain.NewBatchProvider("  ", &batchBackendStub{}, nil)
	_, err = missingID.Transcribe(context.Background(), sttchain.Request{})
	require.ErrorContains(t, err, "not configured")

	var nilProvider *sttchain.BatchProvider
	require.Equal(t, sttchain.TierLocal, nilProvider.Type())
	require.Empty(t, nilProvider.Model())
	require.False(t, nilProvider.IsAvailable(context.Background()))
	require.False(t, nilProvider.IsServiceable(context.Background()))
	_, err = nilProvider.Transcribe(context.Background(), sttchain.Request{})
	require.ErrorContains(t, err, "not configured")
	stream, err := nilProvider.TranscribeStreaming(context.Background(), sttchain.StreamStart{}, nil)
	require.NoError(t, err)
	require.Nil(t, stream)
}
