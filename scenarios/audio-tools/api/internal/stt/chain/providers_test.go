package sttchain_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/capabilities"
	"audio-tools/internal/stt/chain"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/internal/stt/pipeline"
	"audio-tools/internal/stt/whisperinfo"
	whisperinfomocks "audio-tools/testsupport/stt/whisperinfo/mocks"
)

type stubChecker struct{ s capabilities.Status }

func (f stubChecker) Check(context.Context) (capabilities.Status, string) { return f.s, "" }

// TestLocalProvider_PlumbsWords asserts the LocalProvider forwards
// per-word timing from the /asr response when it fits the decoded source.
// A bad timing sequence leaves the transcript and confidence available.
func TestLocalProvider_PlumbsWords(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"text":"alpha bravo","duration":5.0,"segments":[
			{"no_speech_prob":0.1,"avg_logprob":-0.3,"words":[
				{"word":"alpha","start":0.0,"end":0.4,"probability":0.9},
				{"word":"bravo","start":0.4,"end":0.9,"probability":0.85}
			]}]}`))
	}))
	defer srv.Close()

	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	caps := capabilities.NewRegistry(
		[]capabilities.Def{{ID: "whisper-stt", DependencyKind: capabilities.DependencyResource, DependencySlug: "whisper"}},
		map[string]capabilities.Checker{"whisper-stt": stubChecker{capabilities.StatusAvailable}},
		time.Minute,
	)
	svc := pipeline.NewWhisperTranscriber(
		caps,
		srv.URL+"/asr?output=json", srv.Client(), engine,
	)
	infoFake := &whisperinfomocks.FakeClient{Info: whisperinfo.Info{ModelID: "whisper-medium"}}
	p := sttchain.NewLocalProviderWith(svc, nil, infoFake)

	audio := make([]byte, 2*audioformat.CanonicalSampleRate)
	audio[0] = 1
	res, err := p.Transcribe(context.Background(), sttchain.Request{
		Audio: audio, Format: "pcm_s16le", Language: "en",
	})
	require.NoError(t, err)
	require.Equal(t, "alpha bravo", res.Text)
	require.Equal(t, "whisper-local", res.ProviderID)
	require.Equal(t, "en", res.DetectedLanguage)
	require.InDelta(t, 1.0, res.DurationSeconds, 1e-9)
	require.NotNil(t, res.Confidence)
	require.InDelta(t, 0.1, res.Confidence.NoSpeechProb, 1e-9)
	require.InDelta(t, -0.3, res.Confidence.AvgLogProb, 1e-9)
	require.Len(t, res.Words, 2)
	require.Equal(t, "alpha", res.Words[0].Word)
	require.InDelta(t, 0.4, res.Words[0].End, 1e-9)
	require.Equal(t, "bravo", res.Words[1].Word)
	require.InDelta(t, 0.9, res.Words[1].End, 1e-9)

	// The source ends at 0.8 s even though the reply claims 5 s.
	truncated, err := p.Transcribe(context.Background(), sttchain.Request{
		Audio: audio[:2*12800], Format: "pcm_s16le", Language: "en",
	})
	require.NoError(t, err)
	require.Equal(t, res.Text, truncated.Text)
	require.Equal(t, res.Confidence, truncated.Confidence)
	require.Empty(t, truncated.Words)
}

func TestLocalProvider_WithholdsImpossibleSingleWordTiming(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"text":"I have more","duration":120.0,"segments":[
			{"no_speech_prob":0.1,"avg_logprob":-0.3,"words":[
				{"word":"I","start":10.0,"end":33.99,"probability":0.35},
				{"word":" have","start":34.0,"end":34.2,"probability":0.9},
				{"word":" more","start":34.2,"end":34.5,"probability":0.9}
			]}]}`))
	}))
	defer srv.Close()

	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	caps := capabilities.NewRegistry(
		[]capabilities.Def{{ID: "whisper-stt", DependencyKind: capabilities.DependencyResource, DependencySlug: "whisper"}},
		map[string]capabilities.Checker{"whisper-stt": stubChecker{capabilities.StatusAvailable}},
		time.Minute,
	)
	svc := pipeline.NewWhisperTranscriber(
		caps,
		srv.URL+"/asr?output=json",
		srv.Client(),
		engine,
	)
	infoFake := &whisperinfomocks.FakeClient{Info: whisperinfo.Info{ModelID: "whisper-small"}}
	provider := sttchain.NewLocalProviderWith(svc, nil, infoFake)

	// A single token cannot occupy nearly 24 seconds. Keep the valid trailing
	// words for diarization while making the incomplete alignment explicit.
	audio := make([]byte, 120*audioformat.CanonicalSampleRate*audioformat.CanonicalBytesPerSample)
	audio[0] = 1
	result, err := provider.Transcribe(context.Background(), sttchain.Request{
		Audio: audio, Format: "pcm_s16le", Language: "en",
	})
	require.NoError(t, err)
	require.Equal(t, "I have more", result.Text)
	require.NotNil(t, result.Confidence)
	require.Empty(t, result.Words)
	require.True(t, result.WordTimingsPartial)
	require.Equal(t, []string{" have", " more"}, []string{result.PartialWords[0].Word, result.PartialWords[1].Word})
}

func TestLocalProvider_NilSvc(t *testing.T) {
	infoFake := &whisperinfomocks.FakeClient{Info: whisperinfo.Info{ModelID: "whisper-medium"}}
	p := sttchain.NewLocalProviderWith(nil, nil, infoFake)
	require.Equal(t, sttchain.TierLocal, p.Type())
	require.False(t, p.IsAvailable(context.Background()))
	require.Equal(t, "whisper-medium", p.Model())
	_, err := p.Transcribe(context.Background(), sttchain.Request{})
	require.Error(t, err)
	tr := p.Traits()
	require.True(t, tr.Batch)
	require.False(t, tr.Stream)
	ch, err := p.TranscribeStreaming(context.Background(), sttchain.StreamStart{}, nil)
	require.Nil(t, ch)
	require.NoError(t, err)
	// NewLocalProvider with the default EnvClient and env unset → Unknown.
	pDefault := sttchain.NewLocalProvider(nil)
	require.Equal(t, whisperinfo.ModelUnknown, pDefault.Model())
	// Nil info client safely falls back to EnvClient default.
	p2 := sttchain.NewLocalProviderWith(nil, nil, nil)
	require.NotNil(t, p2)
}

type countingEnsurer struct{ calls int }

func (e *countingEnsurer) EnsureRunning(context.Context, string) error {
	e.calls++
	return errors.New("resource start should not run during read-only health")
}

func TestLocalProviderServiceabilityDoesNotReconcileBackend(t *testing.T) {
	caps := capabilities.NewRegistry(
		[]capabilities.Def{{ID: "whisper-stt", DependencyKind: capabilities.DependencyResource, DependencySlug: "whisper"}},
		map[string]capabilities.Checker{"whisper-stt": stubChecker{capabilities.StatusUnavailable}},
		time.Minute,
	)
	ensurer := &countingEnsurer{}
	svc := pipeline.NewWhisperTranscriber(
		caps, "", nil,
		audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false })),
	)
	svc.SetBackendEnsurer(ensurer, "whisper")
	svc.SetAutoEnsure(true)
	provider := sttchain.NewLocalProvider(svc)

	require.False(t, provider.IsServiceable(context.Background()))
	require.Zero(t, ensurer.calls, "inventory liveness must not start Whisper")
	require.False(t, provider.IsAvailable(context.Background()))
	require.Equal(t, 1, ensurer.calls, "the explicit recovery-capable path remains available to active work")
}

func TestBYOKProvider_TypeModelTraits(t *testing.T) {
	streaming := &sttmocks.FakeBYOK{IDStr: "s", Available: true, Streaming: true}
	nonStreaming := &sttmocks.FakeBYOK{IDStr: "n", Available: true}
	p := sttchain.NewBYOKProvider(map[string]sttchain.BYOKAdapter{"s": streaming, "n": nonStreaming})
	require.Equal(t, sttchain.TierBYOK, p.Type())
	require.Equal(t, "byok-dispatched", p.Model())
	require.True(t, p.IsAvailable(context.Background()))
	tr := p.Traits()
	require.True(t, tr.Stream)

	empty := sttchain.NewBYOKProvider(nil)
	require.False(t, empty.IsAvailable(context.Background()))
	require.False(t, empty.Traits().Stream)

	// Missing key.
	_, err := p.Transcribe(context.Background(), sttchain.Request{BYOKProvider: "s"})
	require.Error(t, err)

	// Streaming dispatch decline (no key).
	_, err = p.TranscribeStreaming(context.Background(), sttchain.StreamStart{}, nil)
	require.Error(t, err)
	_, err = p.TranscribeStreaming(context.Background(), sttchain.StreamStart{BYOKKey: "k"}, nil)
	require.ErrorIs(t, err, sttchain.ErrMissingBYOKProvider)
	_, err = p.TranscribeStreaming(context.Background(), sttchain.StreamStart{BYOKKey: "k", BYOKProvider: "missing"}, nil)
	require.ErrorIs(t, err, sttchain.ErrUnknownBYOKProvider)
	// Adapter that declares no streaming returns (nil, nil).
	ch, err := p.TranscribeStreaming(context.Background(), sttchain.StreamStart{BYOKKey: "k", BYOKProvider: "n"}, nil)
	require.Nil(t, ch)
	require.NoError(t, err)
}

func TestVrooliProvider_TypeModelTraitsAvailability(t *testing.T) {
	client := &sttmocks.FakeVrooliClient{Available: true, Result: &sttchain.Result{Text: "x"}}
	p := sttchain.NewVrooliProvider(client)
	require.Equal(t, sttchain.TierVrooli, p.Type())
	require.Equal(t, "lpbs-model", p.Model())
	require.True(t, p.IsAvailable(context.Background()))
	tr := p.Traits()
	require.True(t, tr.Batch)
	require.False(t, tr.Stream)
	// Missing token.
	_, err := p.Transcribe(context.Background(), sttchain.Request{})
	require.Error(t, err)
	// Streaming declined.
	ch, err := p.TranscribeStreaming(context.Background(), sttchain.StreamStart{}, nil)
	require.Nil(t, ch)
	require.NoError(t, err)

	// Nil client variants.
	var nilP *sttchain.VrooliProvider
	require.False(t, nilP.IsAvailable(context.Background()))
	require.Equal(t, "", nilP.Model())
}

func TestVrooliProvider_TranscribeErrorPath(t *testing.T) {
	client := &sttmocks.FakeVrooliClient{Available: true, Err: errors.New("boom")}
	p := sttchain.NewVrooliProvider(client)
	_, err := p.Transcribe(context.Background(), sttchain.Request{LPBSToken: "t"})
	require.Error(t, err)
}

func TestFakeProvider_Methods(t *testing.T) {
	fp := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true, Stream: true})
	require.Equal(t, sttchain.TierLocal, fp.Type())
	require.True(t, fp.IsAvailable(context.Background()))
	require.Equal(t, "fake", fp.Model())
	require.True(t, fp.Traits().Stream)
	res, err := fp.Transcribe(context.Background(), sttchain.Request{})
	require.NoError(t, err)
	require.Equal(t, "x", res.Text)

	// Err path
	fp.Err = errors.New("x")
	_, err = fp.Transcribe(context.Background(), sttchain.Request{})
	require.Error(t, err)
	fp.Err = nil

	// TranscribeFn override
	fp.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		return &sttchain.Result{Text: "fn"}, nil
	}
	res, _ = fp.Transcribe(context.Background(), sttchain.Request{})
	require.Equal(t, "fn", res.Text)

	// TranscribeStreaming default
	ch, err := fp.TranscribeStreaming(context.Background(), sttchain.StreamStart{}, nil)
	require.Nil(t, ch)
	require.NoError(t, err)

	// StreamFn override
	out := make(chan sttchain.StreamEvent)
	close(out)
	fp.StreamFn = func(context.Context, sttchain.StreamStart, <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
		return out, nil
	}
	got, err := fp.TranscribeStreaming(context.Background(), sttchain.StreamStart{}, nil)
	require.NoError(t, err)
	require.NotNil(t, got)
}

func TestFakeBYOK_IsAvailable(t *testing.T) {
	f := &sttmocks.FakeBYOK{Available: true}
	require.True(t, f.IsAvailable(context.Background(), "k"))
}

func TestFakeBatchExecutor(t *testing.T) {
	e := &sttmocks.FakeBatchExecutor{Result: &sttchain.Result{Text: "r"}}
	res, err := e.Execute(context.Background(), sttchain.Request{})
	require.NoError(t, err)
	require.Equal(t, "r", res.Text)
	e.Err = errors.New("x")
	_, err = e.Execute(context.Background(), sttchain.Request{})
	require.Error(t, err)
	e.Err = nil
	e.ExecuteFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		return &sttchain.Result{Text: "fn"}, nil
	}
	res, _ = e.Execute(context.Background(), sttchain.Request{})
	require.Equal(t, "fn", res.Text)

	// Default-only fallback.
	e2 := &sttmocks.FakeBatchExecutor{}
	res2, err := e2.Execute(context.Background(), sttchain.Request{})
	require.NoError(t, err)
	require.NotNil(t, res2)
}
