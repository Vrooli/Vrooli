package segmenter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"audio-tools/internal/stt/chain"
	"audio-tools/internal/audioformat"
	afmocks "audio-tools/testsupport/audioformat/mocks"
	"audio-tools/internal/capabilities"
	"audio-tools/internal/stt"
	pipeline "audio-tools/internal/stt/pipeline"
	"audio-tools/testsupport/stt/segmenter/testaudio"
)

// fakeChecker forces a capability status without probing a real resource.
type fakeChecker struct{ status capabilities.Status }

func (f fakeChecker) Check(context.Context) (capabilities.Status, string) { return f.status, "" }

// whisperStub returns an httptest server that answers the Whisper /asr
// endpoint with a fixed transcript. The caller MUST defer srv.Close()
// before the deferred goleak check so the server goroutines are reaped
// first (t.Cleanup runs after defers, which goleak would flag).
func whisperStub(t *testing.T, text string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"text": text})
	}))
}

// noKeepAliveClient avoids lingering idle HTTP connections that goleak
// would otherwise flag after the test returns.
func noKeepAliveClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
}

func TestNormalizeChunksEmptyUndeclaredStreamReturnsClosedPCMChannel(t *testing.T) {
	chunks := make(chan sttchain.AudioChunk)
	close(chunks)
	events := make(chan sttchain.StreamEvent, 1)
	out, rewritten, cleanup, err := New(Deps{}).normalizeChunks(context.Background(), sttchain.StreamStart{}, chunks, events)
	require.NoError(t, err)
	cleanup()
	require.Equal(t, "", rewritten.InputFormat)
	_, ok := <-out
	require.False(t, ok, "empty undeclared input must produce a closed channel")
}

// availableWhisperRegistry builds a registry reporting whisper-stt
// available so the LocalProvider is eligible.
func availableWhisperRegistry() *capabilities.Registry {
	return capabilities.NewRegistry(
		[]capabilities.Def{{ID: "whisper-stt", DependencyKind: capabilities.DependencyResource, DependencySlug: "whisper"}},
		map[string]capabilities.Checker{"whisper-stt": fakeChecker{capabilities.StatusAvailable}},
		time.Minute,
	)
}

// localChainWithWhisper wires a Chain whose Local tier transcribes via the
// stub Whisper, sharing one audioformat engine for decode + WAV wrap.
func localChainWithWhisper(t *testing.T, engine *audioformat.Engine, whisperURL string, client *http.Client) (*sttchain.Chain, *stt.Selector) {
	t.Helper()
	svc := pipeline.NewWhisperTranscriber(
		availableWhisperRegistry(),
		whisperURL+"/asr?output=json",
		client,
		engine,
	)
	local := sttchain.NewLocalProvider(svc)
	chain := sttchain.NewChain(sttchain.Options{Local: local, EnableLocal: true})
	return chain, stt.NewSelectorWith(chain, engine)
}

func collect(t *testing.T, events <-chan sttchain.StreamEvent) (segments []string, finalText string, fellBack bool) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			switch ev.Kind {
			case sttchain.StreamEventSegment:
				if ev.Segment != nil {
					segments = append(segments, ev.Segment.Text)
				}
			case sttchain.StreamEventDone:
				if ev.Done != nil {
					finalText = ev.Done.FinalText
					fellBack = ev.Done.FellBackToUnary
				}
			}
		case <-timeout:
			t.Fatal("timed out collecting events")
			return
		}
	}
}

func feed(audio []byte, n int) chan sttchain.AudioChunk {
	ch := make(chan sttchain.AudioChunk, n+1)
	step := len(audio) / n
	for i := 0; i < n; i++ {
		lo := i * step
		hi := lo + step
		if i == n-1 {
			hi = len(audio)
		}
		ch <- sttchain.AudioChunk{Audio: audio[lo:hi]}
	}
	close(ch)
	return ch
}

// TestSegmenterNormalizesWebMThroughVAD feeds a stream DECLARED as webm
// through the VAD strategy. The fake decode process (identity transform)
// stands in for ffmpeg, so the PCM fixture round-trips; the assertion is
// that a decode process was started (normalization ran) and the strategy
// produced a transcript from the stub Whisper.
func TestSegmenterNormalizesWebMThroughVAD(t *testing.T) {
	defer goleak.VerifyNone(t, ignoreDependencyGoroutines())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ws := whisperStub(t, "hello")
	defer ws.Close()
	proc := &afmocks.FakeProcessRunner{} // identity transform
	engine := audioformat.New(audioformat.WithProcessRunner(proc), audioformat.WithFfmpegProbe(func() bool { return true }))
	chain, selector := localChainWithWhisper(t, engine, ws.URL, noKeepAliveClient())

	seg := New(Deps{Chain: chain, Selector: selector, Engine: engine})
	events := make(chan sttchain.StreamEvent, 64)
	start := sttchain.StreamStart{InputFormat: "webm"}
	encoded := feed(testaudio.SpeechTonePauseTone3s(), 3)
	chunks := make(chan sttchain.AudioChunk, 3)
	for sequence := uint64(0); sequence < 3; sequence++ {
		chunk := <-encoded
		chunk.Sequence = sequence
		// The declared source timeline intentionally differs from the fake
		// decoder's frame timeline. Its frame indexes must never reach clients.
		chunk.StartSample = int64(sequence) * 14
		chunk.EndSample = chunk.StartSample + 14
		chunks <- chunk
	}
	close(chunks)
	go func() { _ = seg.Run(ctx, start, stt.Defaults(), chunks, events) }()
	transcript := make(chan sttchain.StreamEvent, 64)
	var acknowledgements []*sttchain.AcknowledgementEvent
	for ev := range events {
		if ev.Kind == sttchain.StreamEventAcknowledgement {
			acknowledgements = append(acknowledgements, ev.Acknowledgement)
			continue
		}
		transcript <- ev
	}
	close(transcript)

	segments, final, _ := collect(t, transcript)
	require.Len(t, proc.Calls, 1, "a decode process must be started for webm input")
	require.NotEmpty(t, segments, "expected at least one transcribed segment")
	require.Equal(t, "hello", final)
	require.Equal(t, []*sttchain.AcknowledgementEvent{{
		ReceivedSequence: 2, ReceivedEndSample: 42, ProcessedSequence: 2, ProcessedEndSample: 42,
	}}, acknowledgements)
}

// TestSegmenterPCMFastPathNoDecodeProcess declares PCM, so no ffmpeg
// process is started — the browser fast-path.
func TestSegmenterPCMFastPathNoDecodeProcess(t *testing.T) {
	defer goleak.VerifyNone(t, ignoreDependencyGoroutines())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ws := whisperStub(t, "hello")
	defer ws.Close()
	proc := &afmocks.FakeProcessRunner{}
	engine := audioformat.New(audioformat.WithProcessRunner(proc), audioformat.WithFfmpegProbe(func() bool { return true }))
	chain, selector := localChainWithWhisper(t, engine, ws.URL, noKeepAliveClient())

	seg := New(Deps{Chain: chain, Selector: selector, Engine: engine})
	events := make(chan sttchain.StreamEvent, 64)
	start := sttchain.StreamStart{InputFormat: "pcm_s16le"}
	go func() { _ = seg.Run(ctx, start, stt.Defaults(), feed(testaudio.SpeechTonePauseTone3s(), 3), events) }()

	_, final, _ := collect(t, events)
	require.Empty(t, proc.Calls, "PCM fast-path must not start a decode process")
	require.Equal(t, "hello", final)
}

func TestSegmenterNoFfmpegRespectsNativeWhisperFormats(t *testing.T) {
	defer goleak.VerifyNone(t, ignoreDependencyGoroutines())
	for _, format := range []string{"flac", "webm"} {
		t.Run(format, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			uploads := make(chan string, 2)
			ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				file, header, err := request.FormFile("audio_file")
				if err != nil {
					http.Error(w, "invalid audio upload", http.StatusBadRequest)
					return
				}
				defer file.Close()
				uploads <- header.Filename
				_ = json.NewEncoder(w).Encode(map[string]string{"text": "hello"})
			}))
			defer ws.Close()
			proc := &afmocks.FakeProcessRunner{}
			engine := audioformat.New(audioformat.WithProcessRunner(proc), audioformat.WithFfmpegProbe(func() bool { return false }))
			chain, selector := localChainWithWhisper(t, engine, ws.URL, noKeepAliveClient())

			seg := New(Deps{Chain: chain, Selector: selector, Engine: engine})
			events := make(chan sttchain.StreamEvent, 64)
			done := make(chan error, 1)
			start := sttchain.StreamStart{InputFormat: format}
			go func() { done <- seg.Run(ctx, start, stt.Defaults(), feed([]byte("container fixture"), 3), events) }()

			_, final, fellBack := collect(t, events)
			err := <-done
			require.Empty(t, proc.Calls, "no streaming decode process without ffmpeg")
			require.True(t, fellBack, "buffered fallback must mark FellBackToUnary")
			if format == "flac" {
				require.NoError(t, err)
				require.Equal(t, "hello", final)
				require.Len(t, uploads, 1)
				require.Equal(t, "recording.flac", <-uploads)
			} else {
				require.ErrorIs(t, err, audioformat.ErrFfmpegRequired)
				require.Empty(t, final)
				require.Empty(t, uploads)
			}
		})
	}
}

type decodeFailureProcess struct{}

func (p *decodeFailureProcess) Write(b []byte) (int, error) { return len(b), nil }
func (p *decodeFailureProcess) Read([]byte) (int, error) {
	return 0, errors.New("ffmpeg decode exploded")
}
func (p *decodeFailureProcess) CloseInput() error { return nil }
func (p *decodeFailureProcess) Close() error      { return nil }

type decodeFailureRunner struct{}

func (decodeFailureRunner) Start(context.Context, string, []string) (audioformat.Process, error) {
	return &decodeFailureProcess{}, nil
}

// TestNormalizeChunksReportsDecoderFailure pins the difference between a clean
// EOF and a dead decoder. Before this guard, a mid-stream ffmpeg failure closed
// the Frames channel exactly like EOF, so the turn was marked complete and the
// missing audio was invisible.
func TestNormalizeChunksReportsDecoderFailure(t *testing.T) {
	engine := audioformat.New(
		audioformat.WithProcessRunner(decodeFailureRunner{}),
		audioformat.WithFfmpegProbe(func() bool { return true }),
	)
	chunks := make(chan sttchain.AudioChunk, 1)
	chunks <- sttchain.AudioChunk{Audio: []byte{1, 2, 3, 4}}
	close(chunks)
	events := make(chan sttchain.StreamEvent, 4)

	out, _, cleanup, err := New(Deps{Engine: engine}).normalizeChunks(context.Background(), sttchain.StreamStart{InputFormat: "webm"}, chunks, events)
	require.NoError(t, err)
	defer cleanup()

	for range out {
	}

	select {
	case event := <-events:
		require.Equal(t, sttchain.StreamEventError, event.Kind)
		require.ErrorIs(t, event.Error, audioformat.ErrStreamDecode)
	case <-time.After(2 * time.Second):
		t.Fatal("decoder failure was not reported to the event stream")
	}
}
