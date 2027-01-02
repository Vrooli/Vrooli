package audioports

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"swarm-manager/integrations/audiotools"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	summv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/summarize"
	ttsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts"
)

// -----------------------------------------------------------------------------
// isTransportFailure
// -----------------------------------------------------------------------------

func TestIsTransportFailure(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"unavailable", connect.NewError(connect.CodeUnavailable, errors.New("x")), true},
		{"deadline", connect.NewError(connect.CodeDeadlineExceeded, errors.New("x")), true},
		{"internal", connect.NewError(connect.CodeInternal, errors.New("x")), false},
		{"plain", errors.New("not connect"), false},
		{"nil", nil, false},
	}
	for _, c := range cases {
		if got := isTransportFailure(c.err); got != c.want {
			t.Errorf("%s: isTransportFailure = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRemoteSpeechTextProcessorCoalescesConcurrentMisses(t *testing.T) {
	c := newTestClient(t)
	const callers = 12
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	var normCalls, splitCalls int
	c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{
		normalize: func() (*ttsv1.NormalizeForSpeechResponse, error) {
			normCalls++
			entered <- struct{}{}
			<-release
			return &ttsv1.NormalizeForSpeechResponse{Text: "normalized"}, nil
		},
		split: func() (*ttsv1.SplitParagraphsResponse, error) {
			splitCalls++
			entered <- struct{}{}
			<-release
			return &ttsv1.SplitParagraphsResponse{Paragraphs: []string{"one", "two"}}, nil
		},
	}})
	p := &RemoteSpeechTextProcessor{Client: c}
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if got := p.NormalizeForSpeech("same"); got != "normalized" {
				t.Errorf("normalize = %q", got)
			}
		}()
		go func() {
			defer wg.Done()
			if got := p.SplitIntoParagraphs("same"); len(got) != 2 || got[0] != "one" {
				t.Errorf("split = %v", got)
			}
		}()
	}
	waitForWaiters := func(name string, count func() int) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if count() == callers-1 {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("%s callers did not join the in-flight request", name)
	}
	for i := 0; i < 2; i++ {
		<-entered
	}
	waitForWaiters("normalize", func() int { p.mu.Lock(); defer p.mu.Unlock(); return p.normFlights["same"].waiters })
	waitForWaiters("split", func() int { p.mu.Lock(); defer p.mu.Unlock(); return p.splitFlights["same"].waiters })
	close(release)
	wg.Wait()
	if normCalls != 1 || splitCalls != 1 {
		t.Fatalf("RPC counts normalize=%d split=%d; want one each", normCalls, splitCalls)
	}
}

// -----------------------------------------------------------------------------
// RemoteSpeechToText.Transcribe
// -----------------------------------------------------------------------------

func TestRemoteSTTTranscribe(t *testing.T) {
	ctx := context.Background()

	t.Run("nil client", func(t *testing.T) {
		r := &RemoteSpeechToText{}
		_, err := r.Transcribe(ctx, nil, STTOptions{})
		if !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable, got %v", err)
		}
	})

	t.Run("happy path", func(t *testing.T) {
		c := newTestClient(t)
		stt := &fakeSTT{resp: &sttv1.TranscribeResponse{
			Text: "hello world", ProviderTier: commonv1.ProviderTier_PROVIDER_TIER_LOCAL,
			PolicyDetails: map[string]string{"speaker_policy": "degraded"},
			ProviderId:    "whisper-stt", ModelId: "whisper-small",
		}}
		c.ReplaceClients(audiotools.ClientSet{STT: stt})
		r := &RemoteSpeechToText{Client: c}
		got, err := r.Transcribe(ctx, []byte{1}, STTOptions{Language: "en", Format: AudioFormatWebM})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := STTResult{SpeakerPolicy: "degraded", Text: "hello world", ProviderTier: ProviderTierLocal, ProviderID: "whisper-stt", ModelID: "whisper-small"}
		if got != want {
			t.Errorf("result = %+v, want %+v", got, want)
		}
		if stt.got.Msg.GetFormat() != commonv1.AudioFormat_AUDIO_FORMAT_WEBM {
			t.Errorf("forwarded format = %s, want WebM", stt.got.Msg.GetFormat())
		}
	})

	t.Run("explicit model route is forwarded without tier credentials", func(t *testing.T) {
		c := newTestClient(t)
		stt := &fakeSTT{resp: &sttv1.TranscribeResponse{Text: "local result"}}
		c.ReplaceClients(audiotools.ClientSet{STT: stt})
		credentialCalls := 0
		r := &RemoteSpeechToText{Client: c, Credentials: func(context.Context) audiotools.Credentials {
			credentialCalls++
			return audiotools.Credentials{BYOKProvider: "openai", BYOKKey: "secret", LPBSToken: "paid-token"}
		}}
		const modelID = "sherpa-onnx-zipformer-en-2023-06-26"
		_, err := r.Transcribe(ctx, []byte{1}, STTOptions{ProviderTier: "local", ProviderID: "sherpa", ModelID: modelID})
		if err != nil {
			t.Fatalf("Transcribe: %v", err)
		}
		if stt.got == nil {
			t.Fatal("STT request was not captured")
		}
		if got := stt.got.Header().Get("X-Audio-Model-ID"); got != modelID {
			t.Fatalf("model route header = %q, want exact %q", got, modelID)
		}
		if got := stt.got.Header().Get("X-Audio-Provider-Tier"); got != "local" {
			t.Errorf("provider tier = %q, want local", got)
		}
		if got := stt.got.Header().Get("X-Audio-Provider-ID"); got != "sherpa" {
			t.Errorf("provider ID = %q, want sherpa", got)
		}
		if credentialCalls != 0 {
			t.Fatalf("tier credentials requested %d times for explicit model route", credentialCalls)
		}
		for _, name := range []string{"X-Audio-BYOK-Key", "X-Audio-BYOK-Provider", "X-Audio-LPBS-Token"} {
			if got := stt.got.Header().Get(name); got != "" {
				t.Errorf("unexpected %s on explicit model route", name)
			}
		}
	})

	t.Run("no model preserves credential behavior", func(t *testing.T) {
		c := newTestClient(t)
		stt := &fakeSTT{resp: &sttv1.TranscribeResponse{Text: "default result"}}
		c.ReplaceClients(audiotools.ClientSet{STT: stt})
		r := &RemoteSpeechToText{Client: c, Credentials: func(context.Context) audiotools.Credentials {
			return audiotools.Credentials{BYOKProvider: "openai", BYOKKey: "secret"}
		}}
		if _, err := r.Transcribe(ctx, []byte{1}, STTOptions{}); err != nil {
			t.Fatalf("Transcribe: %v", err)
		}
		if got := stt.got.Header().Get("X-Audio-Model-ID"); got != "" {
			t.Errorf("unexpected model route header %q", got)
		}
		if stt.got.Header().Get("X-Audio-BYOK-Key") != "secret" || stt.got.Header().Get("X-Audio-BYOK-Provider") != "openai" {
			t.Errorf("existing credential behavior not preserved: %v", stt.got.Header())
		}
	})

	t.Run("empty response", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{STT: &fakeSTT{resp: nil}}) // returns nil,nil -> empty response branch
		r := &RemoteSpeechToText{Client: c}
		_, err := r.Transcribe(ctx, nil, STTOptions{})
		if err == nil || err.Error() != "audiotools: empty transcribe response" {
			t.Fatalf("want empty response error, got %v", err)
		}
	})

	t.Run("transport failure normalizes + re-resolves", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{STT: &fakeSTT{err: unavailableErr()}})
		r := &RemoteSpeechToText{Client: c}
		_, err := r.Transcribe(ctx, nil, STTOptions{})
		if !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want normalized ErrUnavailable, got %v", err)
		}
		if c.Resolved() {
			t.Error("expected HandleTransportFailure to mark client unresolved")
		}
	})

	t.Run("non-transport error does not re-resolve", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{STT: &fakeSTT{err: connect.NewError(connect.CodeInvalidArgument, errors.New("bad"))}})
		r := &RemoteSpeechToText{Client: c}
		_, err := r.Transcribe(ctx, nil, STTOptions{})
		if !errors.Is(err, audiotools.ErrInvalidArgument) {
			t.Fatalf("want ErrInvalidArgument, got %v", err)
		}
		if !c.Resolved() {
			t.Error("non-transport error must not unresolve the client")
		}
	})
}

// -----------------------------------------------------------------------------
// RemoteTextToSpeech
// -----------------------------------------------------------------------------

func TestRemoteTTSSynthesize(t *testing.T) {
	ctx := context.Background()

	t.Run("nil client", func(t *testing.T) {
		r := &RemoteTextToSpeech{}
		_, err := r.Synthesize(ctx, TTSRequest{})
		if !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable, got %v", err)
		}
	})

	t.Run("happy path", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{synthesize: func() (*ttsv1.SynthesizeResponse, error) {
			return &ttsv1.SynthesizeResponse{Audio: []byte{9, 9}, ContentType: "audio/mpeg"}, nil
		}}})
		r := &RemoteTextToSpeech{Client: c}
		got, err := r.Synthesize(ctx, TTSRequest{Input: "hi", ResponseFormat: "mp3"})
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if string(got.Audio) != "\x09\x09" || got.ContentType != "audio/mpeg" {
			t.Errorf("result mismatch: %+v", got)
		}
	})

	t.Run("empty response", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{synthesize: func() (*ttsv1.SynthesizeResponse, error) { return nil, nil }}})
		r := &RemoteTextToSpeech{Client: c}
		_, err := r.Synthesize(ctx, TTSRequest{})
		if err == nil || err.Error() != "audiotools: empty synthesize response" {
			t.Fatalf("want empty synthesize error, got %v", err)
		}
	})

	t.Run("transport failure", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{synthesize: func() (*ttsv1.SynthesizeResponse, error) { return nil, unavailableErr() }}})
		r := &RemoteTextToSpeech{Client: c}
		_, err := r.Synthesize(ctx, TTSRequest{})
		if !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable, got %v", err)
		}
		if c.Resolved() {
			t.Error("expected re-resolve scheduled")
		}
	})
}

func TestRemoteTTSListVoices(t *testing.T) {
	ctx := context.Background()

	t.Run("nil client", func(t *testing.T) {
		r := &RemoteTextToSpeech{}
		_, err := r.ListVoices(ctx)
		if !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable, got %v", err)
		}
	})

	t.Run("happy path", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{listVoices: func() (*ttsv1.ListVoicesResponse, error) {
			return &ttsv1.ListVoicesResponse{Voices: []*ttsv1.Voice{
				{Id: "af_heart", Name: "Heart"},
				{Id: "am_adam", Name: "Adam"},
			}}, nil
		}}})
		r := &RemoteTextToSpeech{Client: c}
		got, err := r.ListVoices(ctx)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if len(got) != 2 || got[0].ID != "af_heart" || got[0].Name != "Heart" || got[1].ID != "am_adam" {
			t.Errorf("voices mismatch: %+v", got)
		}
	})

	t.Run("nil response yields nil slice", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{listVoices: func() (*ttsv1.ListVoicesResponse, error) { return nil, nil }}})
		r := &RemoteTextToSpeech{Client: c}
		got, err := r.ListVoices(ctx)
		if err != nil || got != nil {
			t.Fatalf("want nil,nil got %v,%v", got, err)
		}
	})

	t.Run("transport failure", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{listVoices: func() (*ttsv1.ListVoicesResponse, error) { return nil, unavailableErr() }}})
		r := &RemoteTextToSpeech{Client: c}
		_, err := r.ListVoices(ctx)
		if !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable, got %v", err)
		}
		if c.Resolved() {
			t.Error("expected re-resolve")
		}
	})
}

func TestRemoteTTSGetCached(t *testing.T) {
	ctx := context.Background()

	t.Run("nil client", func(t *testing.T) {
		r := &RemoteTextToSpeech{}
		_, ok := r.GetCached(ctx, CacheLookup{})
		if ok {
			t.Fatal("want miss on nil client")
		}
	})

	t.Run("hit", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{getCache: func() (*ttsv1.GetCacheResponse, error) {
			return &ttsv1.GetCacheResponse{Hit: true, Audio: []byte{7}, ContentType: "audio/wav"}, nil
		}}})
		r := &RemoteTextToSpeech{Client: c}
		got, ok := r.GetCached(ctx, CacheLookup{EventID: "e1"})
		if !ok {
			t.Fatal("want hit")
		}
		if string(got.Audio) != "\x07" || got.ContentType != "audio/wav" {
			t.Errorf("result mismatch: %+v", got)
		}
	})

	t.Run("miss when Hit=false", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{getCache: func() (*ttsv1.GetCacheResponse, error) {
			return &ttsv1.GetCacheResponse{Hit: false}, nil
		}}})
		r := &RemoteTextToSpeech{Client: c}
		if _, ok := r.GetCached(ctx, CacheLookup{}); ok {
			t.Fatal("want miss when Hit=false")
		}
	})

	t.Run("miss on error", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{getCache: func() (*ttsv1.GetCacheResponse, error) { return nil, unavailableErr() }}})
		r := &RemoteTextToSpeech{Client: c}
		if _, ok := r.GetCached(ctx, CacheLookup{}); ok {
			t.Fatal("want miss on error")
		}
	})
}

// -----------------------------------------------------------------------------
// RemotePlaybackEventRecorder
// -----------------------------------------------------------------------------

func TestRemotePlaybackEventRecorder(t *testing.T) {
	ctx := context.Background()

	t.Run("nil client", func(t *testing.T) {
		r := &RemotePlaybackEventRecorder{}
		if err := r.RecordPlaybackEvent(ctx, PlaybackEvent{}); !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable, got %v", err)
		}
	})

	t.Run("happy path", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{recordEvent: func() (*ttsv1.RecordPlaybackEventResponse, error) {
			return &ttsv1.RecordPlaybackEventResponse{}, nil
		}}})
		r := &RemotePlaybackEventRecorder{Client: c}
		if err := r.RecordPlaybackEvent(ctx, PlaybackEvent{Source: "ui", Stage: "start"}); err != nil {
			t.Fatalf("err: %v", err)
		}
	})

	t.Run("transport failure", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{recordEvent: func() (*ttsv1.RecordPlaybackEventResponse, error) { return nil, unavailableErr() }}})
		r := &RemotePlaybackEventRecorder{Client: c}
		if err := r.RecordPlaybackEvent(ctx, PlaybackEvent{}); !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable, got %v", err)
		}
		if c.Resolved() {
			t.Error("expected re-resolve")
		}
	})
}

// -----------------------------------------------------------------------------
// RemoteSpeechTextProcessor (caching + fallback-to-input)
// -----------------------------------------------------------------------------

func TestRemoteProcessorNormalize(t *testing.T) {
	t.Run("nil client returns input", func(t *testing.T) {
		var r *RemoteSpeechTextProcessor
		if got := r.NormalizeForSpeech("abc"); got != "abc" {
			t.Errorf("nil receiver: got %q", got)
		}
		r2 := &RemoteSpeechTextProcessor{}
		if got := r2.NormalizeForSpeech("abc"); got != "abc" {
			t.Errorf("nil client: got %q", got)
		}
	})

	t.Run("happy path + cache", func(t *testing.T) {
		c := newTestClient(t)
		calls := 0
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{normalize: func() (*ttsv1.NormalizeForSpeechResponse, error) {
			calls++
			return &ttsv1.NormalizeForSpeechResponse{Text: "normalized"}, nil
		}}})
		r := &RemoteSpeechTextProcessor{Client: c}
		if got := r.NormalizeForSpeech("raw"); got != "normalized" {
			t.Errorf("got %q", got)
		}
		// second call must hit the cache, not the fake.
		if got := r.NormalizeForSpeech("raw"); got != "normalized" {
			t.Errorf("cached got %q", got)
		}
		if calls != 1 {
			t.Errorf("expected 1 RPC call (rest cached), got %d", calls)
		}
	})

	t.Run("error falls back to input", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{normalize: func() (*ttsv1.NormalizeForSpeechResponse, error) { return nil, unavailableErr() }}})
		r := &RemoteSpeechTextProcessor{Client: c}
		if got := r.NormalizeForSpeech("raw"); got != "raw" {
			t.Errorf("fallback: got %q", got)
		}
	})
}

func TestRemoteProcessorSplit(t *testing.T) {
	t.Run("nil client returns single paragraph", func(t *testing.T) {
		r := &RemoteSpeechTextProcessor{}
		got := r.SplitIntoParagraphs("abc")
		if len(got) != 1 || got[0] != "abc" {
			t.Errorf("got %+v", got)
		}
	})

	t.Run("happy path + cache", func(t *testing.T) {
		c := newTestClient(t)
		calls := 0
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{split: func() (*ttsv1.SplitParagraphsResponse, error) {
			calls++
			return &ttsv1.SplitParagraphsResponse{Paragraphs: []string{"p1", "p2"}}, nil
		}}})
		r := &RemoteSpeechTextProcessor{Client: c}
		got := r.SplitIntoParagraphs("raw")
		if len(got) != 2 || got[0] != "p1" || got[1] != "p2" {
			t.Errorf("got %+v", got)
		}
		_ = r.SplitIntoParagraphs("raw")
		if calls != 1 {
			t.Errorf("expected 1 RPC call (rest cached), got %d", calls)
		}
	})

	t.Run("cached paragraphs do not alias provider or caller slices", func(t *testing.T) {
		c := newTestClient(t)
		providerParagraphs := []string{"p1", "p2"}
		calls := 0
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{split: func() (*ttsv1.SplitParagraphsResponse, error) {
			calls++
			return &ttsv1.SplitParagraphsResponse{Paragraphs: providerParagraphs}, nil
		}}})
		r := &RemoteSpeechTextProcessor{Client: c}
		first := r.SplitIntoParagraphs("raw")
		first[0] = "caller mutation"
		providerParagraphs[1] = "provider mutation"

		second := r.SplitIntoParagraphs("raw")
		if len(second) != 2 || second[0] != "p1" || second[1] != "p2" {
			t.Fatalf("cached paragraphs changed through an alias: %#v", second)
		}
		if calls != 1 {
			t.Fatalf("expected cached response after one RPC, got %d calls", calls)
		}
	})

	t.Run("error falls back to single paragraph", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{split: func() (*ttsv1.SplitParagraphsResponse, error) { return nil, unavailableErr() }}})
		r := &RemoteSpeechTextProcessor{Client: c}
		got := r.SplitIntoParagraphs("raw")
		if len(got) != 1 || got[0] != "raw" {
			t.Errorf("got %+v", got)
		}
	})
}

func TestRemoteSpeechTextProcessorCachesAreBounded(t *testing.T) {
	const cacheLimit = 256
	c := newTestClient(t)
	normalizeCalls, splitCalls := 0, 0
	c.ReplaceClients(audiotools.ClientSet{TTS: &fakeTTS{
		normalize: func() (*ttsv1.NormalizeForSpeechResponse, error) {
			normalizeCalls++
			return &ttsv1.NormalizeForSpeechResponse{Text: "normalized"}, nil
		},
		split: func() (*ttsv1.SplitParagraphsResponse, error) {
			splitCalls++
			return &ttsv1.SplitParagraphsResponse{Paragraphs: []string{"split"}}, nil
		},
	}})
	processor := &RemoteSpeechTextProcessor{Client: c}
	processor.NormalizeForSpeech("oldest")
	processor.SplitIntoParagraphs("oldest")
	time.Sleep(time.Millisecond)
	for i := range cacheLimit {
		key := "entry-" + strconv.Itoa(i)
		processor.NormalizeForSpeech(key)
		processor.SplitIntoParagraphs(key)
	}
	if len(processor.normCache) != cacheLimit || len(processor.splitCache) != cacheLimit {
		t.Fatalf("cache sizes = %d/%d, want %d entries each", len(processor.normCache), len(processor.splitCache), cacheLimit)
	}
	processor.NormalizeForSpeech("oldest")
	processor.SplitIntoParagraphs("oldest")
	if normalizeCalls != cacheLimit+2 || splitCalls != cacheLimit+2 {
		t.Fatalf("oldest entry was not evicted: RPC counts = %d/%d, want %d each", normalizeCalls, splitCalls, cacheLimit+2)
	}

	oversized := strings.Repeat("x", remoteProcessorCacheMaxBytes)
	processor.NormalizeForSpeech(oversized)
	processor.NormalizeForSpeech(oversized)
	processor.SplitIntoParagraphs(oversized)
	processor.SplitIntoParagraphs(oversized)
	if normalizeCalls != cacheLimit+4 || splitCalls != cacheLimit+4 {
		t.Fatalf("oversized entries were cached: RPC counts = %d/%d, want %d each", normalizeCalls, splitCalls, cacheLimit+4)
	}

	largeA := strings.Repeat("a", remoteProcessorCacheMaxBytes*3/5)
	largeB := strings.Repeat("b", remoteProcessorCacheMaxBytes*3/5)
	processor.NormalizeForSpeech(largeA)
	processor.NormalizeForSpeech(largeB)
	processor.NormalizeForSpeech(largeA)
	processor.SplitIntoParagraphs(largeA)
	processor.SplitIntoParagraphs(largeB)
	processor.SplitIntoParagraphs(largeA)
	if normalizeCalls != cacheLimit+7 || splitCalls != cacheLimit+7 {
		t.Fatalf("byte-budget eviction did not occur: RPC counts = %d/%d, want %d each", normalizeCalls, splitCalls, cacheLimit+7)
	}
}

// -----------------------------------------------------------------------------
// RemoteSummarizer
// -----------------------------------------------------------------------------

func TestRemoteSummarizer(t *testing.T) {
	ctx := context.Background()

	t.Run("nil client", func(t *testing.T) {
		r := &RemoteSummarizer{}
		if _, err := r.Summarize(ctx, SummarizeInput{}); !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable, got %v", err)
		}
	})

	t.Run("happy path maps all fields", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{Summarize: &fakeSummarize{summarize: func() (*summv1.SummarizeResponse, error) {
			return &summv1.SummarizeResponse{
				Text:         "summary",
				PromptTokens: 10,
				OutputTokens: 5,
				ProviderTier: 2, // BYOK
				ProviderId:   "prov",
				ModelId:      "model",
				LatencyMs:    250,
			}, nil
		}}})
		r := &RemoteSummarizer{Client: c}
		got, err := r.Summarize(ctx, SummarizeInput{Text: "long", Level: "heavy"})
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if got.Text != "summary" || got.PromptTokens != 10 || got.OutputTokens != 5 ||
			got.ProviderTier != "byok" || got.ProviderID != "prov" || got.ModelID != "model" {
			t.Errorf("mismatch: %+v", got)
		}
		if got.Latency.Milliseconds() != 250 {
			t.Errorf("latency = %v", got.Latency)
		}
	})

	t.Run("empty response -> ErrUnavailable", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{Summarize: &fakeSummarize{summarize: func() (*summv1.SummarizeResponse, error) { return nil, nil }}})
		r := &RemoteSummarizer{Client: c}
		if _, err := r.Summarize(ctx, SummarizeInput{}); !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable on empty, got %v", err)
		}
	})

	t.Run("transport failure", func(t *testing.T) {
		c := newTestClient(t)
		c.ReplaceClients(audiotools.ClientSet{Summarize: &fakeSummarize{summarize: func() (*summv1.SummarizeResponse, error) { return nil, unavailableErr() }}})
		r := &RemoteSummarizer{Client: c}
		if _, err := r.Summarize(ctx, SummarizeInput{}); !errors.Is(err, audiotools.ErrUnavailable) {
			t.Fatalf("want ErrUnavailable, got %v", err)
		}
		if c.Resolved() {
			t.Error("expected re-resolve")
		}
	})
}
