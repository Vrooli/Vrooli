package pipeline

import (
	"context"
	"encoding/binary"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/audioformat"
	"audio-tools/testsupport/audio/mocks"
)

// captureWhisper records the multipart upload's filename + body so the
// test can assert what the substrate sent to Whisper.
func captureWhisper(t *testing.T, gotFilename, gotBody *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(32 << 20)
		if f := r.MultipartForm; f != nil {
			if files := f.File["audio_file"]; len(files) > 0 {
				*gotFilename = files[0].Filename
				fh, _ := files[0].Open()
				b, _ := io.ReadAll(fh)
				*gotBody = string(b)
			}
		}
		_, _ = w.Write([]byte(`{"text":"transcribed"}`))
	}))
}

func TestTranscribeBytesPCMWrapsWAV(t *testing.T) {
	var filename, body string
	srv := captureWhisper(t, &filename, &body)
	defer srv.Close()

	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	tr, err := TranscribeBytes(context.Background(), srv.URL+"/asr", srv.Client(), engine,
		[]byte{0x01, 0x00, 0x02, 0x00}, "pcm_s16le", "en", "", false)
	require.NoError(t, err)
	require.Equal(t, "transcribed", tr.Text)
	require.Equal(t, "recording.wav", filename)
	require.True(t, strings.HasPrefix(body, "RIFF"), "PCM must be wrapped as WAV before upload")
}

func TestTranscribeBytesSkipsOnlyExactSilence(t *testing.T) {
	var filename, body string
	srv := captureWhisper(t, &filename, &body)
	defer srv.Close()

	runner := mocks.NewFakeRunner([]byte{0, 0, 0, 0}, nil)
	engine := audioformat.New(audioformat.WithRunner(runner), audioformat.WithFfmpegProbe(func() bool { return true }))
	ctx := context.Background()
	for _, input := range []struct {
		format string
		data   []byte
	}{
		{format: "pcm_s16le", data: []byte{0, 0}},
		{format: "webm", data: []byte("declared WebM")},
	} {
		res, err := TranscribeBytes(ctx, srv.URL+"/asr", srv.Client(), engine,
			input.data, input.format, "en", "Context from an earlier turn", false)
		require.NoError(t, err)
		require.Equal(t, TranscriptionResult{}, res)
		require.Empty(t, filename)
	}
	res, err := TranscribeBytes(ctx, srv.URL+"/asr", srv.Client(), engine,
		[]byte{1, 0, 0, 0}, "pcm_s16le", "en", "", false)
	require.NoError(t, err)
	require.Equal(t, "transcribed", res.Text)
	require.Equal(t, "recording.wav", filename)
	require.Equal(t, []byte{1, 0, 0, 0}, []byte(body[44:]))
}

func TestTranscribeBytesDecodesWebMForNativeWhisper(t *testing.T) {
	raw := []byte{0x1a, 0x45, 0xdf, 0xa3, 0x10}
	pcm := []byte{0x01, 0x00, 0x02, 0x00}
	runner := mocks.NewFakeRunner(pcm, nil)
	engine := audioformat.New(audioformat.WithRunner(runner), audioformat.WithFfmpegProbe(func() bool { return true }))
	var filename, body string
	srv := captureWhisper(t, &filename, &body)
	defer srv.Close()

	tr, err := TranscribeBytes(context.Background(), srv.URL+"/asr", srv.Client(), engine, raw, "", "en", "", false)
	require.NoError(t, err)
	require.Equal(t, "transcribed", tr.Text)
	require.Equal(t, "recording.wav", filename)
	require.Len(t, body, 44+len(pcm))
	require.Equal(t, "RIFF", body[:4])
	require.Equal(t, uint32(audioformat.CanonicalSampleRate), binary.LittleEndian.Uint32([]byte(body[24:28])))
	require.Equal(t, pcm, []byte(body[44:]), "all decoded samples must reach Whisper")
	require.Len(t, runner.Calls, 1)
	require.Equal(t, raw, runner.Calls[0].Stdin)
	require.Subset(t, runner.Calls[0].Args, []string{"-xerror", "-protocol_whitelist", "pipe"})
}

func TestTranscribeBytesRejectsUndecodableWebMBeforeDispatch(t *testing.T) {
	var filename, body string
	srv := captureWhisper(t, &filename, &body)
	defer srv.Close()
	const raw = "declared-webm"
	for _, tc := range []struct {
		name   string
		ffmpeg bool
		want   error
	}{
		{"missing decoder", false, audioformat.ErrFfmpegRequired},
		{"oversized decode", true, audioformat.ErrPCMOutputLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := mocks.NewFakeRunner(make([]byte, MaxAudioSize+2), nil)
			engine := audioformat.New(audioformat.WithRunner(runner), audioformat.WithFfmpegProbe(func() bool { return tc.ffmpeg }))
			_, err := TranscribeBytes(context.Background(), srv.URL+"/asr", srv.Client(), engine, []byte(raw), "webm", "", "", false)
			require.ErrorIs(t, err, tc.want)
			require.Empty(t, filename, "invalid or truncated decoded audio must not be sent")
		})
	}
}

func TestTranscribeBytesContainerPassthrough(t *testing.T) {
	var filename, body string
	srv := captureWhisper(t, &filename, &body)
	defer srv.Close()

	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	raw := "fake-flac-bytes"
	tr, err := TranscribeBytes(context.Background(), srv.URL+"/asr", srv.Client(), engine,
		[]byte(raw), "flac", "", "", false)
	require.NoError(t, err)
	require.Equal(t, "transcribed", tr.Text)
	require.Equal(t, "recording.flac", filename)
	require.Equal(t, raw, body, "containers pass straight to Whisper's own decoder")
}

func TestTranscribeBytesUndeclaredUnknownErrors(t *testing.T) {
	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	_, err := TranscribeBytes(context.Background(), "http://unused", http.DefaultClient, engine,
		[]byte("not recognizable audio"), "", "", "", false)
	require.ErrorIs(t, err, audioformat.ErrUnknownFormat)
}

// TestTranscribeBytesParsesConfidenceAndVADFilter asserts the /asr response
// segments are folded into TranscriptionResult confidence, and that the
// vad_filter flag reaches the request query when enabled.
func TestTranscribeBytesParsesConfidenceAndVADFilter(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"text":"hello","segments":[
			{"no_speech_prob":0.2,"avg_logprob":-0.4},
			{"no_speech_prob":0.4,"avg_logprob":-0.8}]}`))
	}))
	defer srv.Close()

	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	tr, err := TranscribeBytes(context.Background(), srv.URL+"/asr?output=json", srv.Client(), engine,
		[]byte{0x01, 0x00, 0x02, 0x00}, "pcm_s16le", "en-US", "", true)
	require.NoError(t, err)
	require.Equal(t, "hello", tr.Text)
	require.True(t, tr.HasConfidence)
	require.InDelta(t, 0.3, tr.NoSpeechProb, 1e-9, "mean no_speech_prob")
	require.InDelta(t, -0.6, tr.AvgLogProb, 1e-9, "mean avg_logprob")
	require.Contains(t, gotQuery, "vad_filter=true")
	require.Contains(t, gotQuery, "language=en")
	require.NotContains(t, gotQuery, "language=en-US")
	require.Contains(t, gotQuery, "word_timestamps=true",
		"word_timestamps must always be requested; OverlapAgree depends on it")
}

func TestTranscribeBytesNormalizesWhisperSegmentFormatting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"text":" first segment\n second segment,\n third segment.\n"}`))
	}))
	defer srv.Close()

	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	tr, err := TranscribeBytes(context.Background(), srv.URL+"/asr?output=json", srv.Client(), engine,
		[]byte{0x01, 0x00, 0x02, 0x00}, "pcm_s16le", "en", "", false)
	require.NoError(t, err)
	require.Equal(t, "first segment second segment, third segment.", tr.Text)
}

func TestTranscribeBytesUsesDeterministicWhisperDecode(t *testing.T) {
	var temperature, temperatureIncrement, splitOnWord string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(32 << 20)
		temperature = r.FormValue("temperature")
		temperatureIncrement = r.FormValue("temperature_inc")
		splitOnWord = r.PostFormValue("split_on_word")
		_, _ = w.Write([]byte(`{"text":"hello"}`))
	}))
	defer srv.Close()

	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	_, err := TranscribeBytes(context.Background(), srv.URL+"/asr?output=json", srv.Client(), engine,
		[]byte{0x01, 0x00, 0x02, 0x00}, "pcm_s16le", "en", "", false)
	require.NoError(t, err)
	require.Equal(t, "0", temperature)
	require.Equal(t, "0", temperatureIncrement)
	require.Equal(t, "true", splitOnWord)
}

// TestTranscribeBytesParsesWordTimestamps asserts that when the backend
// returns segments[].words[], the substrate flattens them in order into
// TranscriptionResult.Words. This is the contract the OverlapAgree
// growing-buffer commit logic depends on: word-end seconds become the
// audio cursor advance.
func TestTranscribeBytesParsesWordTimestamps(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"text":"hello world how are you","segments":[
			{"no_speech_prob":0.1,"avg_logprob":-0.2,"words":[
				{"word":"hello","start":0.00,"end":0.30,"probability":0.95},
				{"word":"world","start":0.30,"end":0.70,"probability":0.92}
			]},
			{"no_speech_prob":0.1,"avg_logprob":-0.2,"words":[
				{"word":"how","start":1.00,"end":1.20,"probability":0.90},
				{"word":"are","start":1.20,"end":1.40,"probability":0.91},
				{"word":"you","start":1.40,"end":1.70,"probability":0.93}
			]}]}`))
	}))
	defer srv.Close()

	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	tr, err := TranscribeBytes(context.Background(), srv.URL+"/asr?output=json", srv.Client(), engine,
		[]byte{0x01, 0x00, 0x02, 0x00}, "pcm_s16le", "en", "", false)
	require.NoError(t, err)
	require.Contains(t, gotQuery, "word_timestamps=true")
	require.Len(t, tr.Words, 5)
	require.Equal(t, "hello", tr.Words[0].Word)
	require.InDelta(t, 0.30, tr.Words[0].End, 1e-9)
	require.Equal(t, "you", tr.Words[4].Word)
	require.InDelta(t, 1.70, tr.Words[4].End, 1e-9)
	require.InDelta(t, 0.93, tr.Words[4].Prob, 1e-9)
}

func TestTranscribeBytesRetainsAvailableWordsWhenGeometryIsMissing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"text":"hello brave world","segments":[{"no_speech_prob":0.1,"avg_logprob":-0.2,"words":[
			{"word":"hello","start":0.0,"end":0.2,"probability":0.9},
			{"word":" brave","start":null,"end":0.5,"probability":0.8},
			{"word":" world","start":0.5,"end":0.8,"probability":0.9}
		]}]}`))
	}))
	defer srv.Close()
	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	tr, err := TranscribeBytes(context.Background(), srv.URL+"/asr", srv.Client(), engine,
		[]byte{0x01, 0x00, 0x02, 0x00}, "pcm_s16le", "en", "", false)
	require.NoError(t, err)
	require.True(t, tr.WordTimingsPartial)
	require.Equal(t, []string{"hello", " world"}, []string{tr.Words[0].Word, tr.Words[1].Word})
}

// TestTranscribeBytesNoSegmentsNoConfidence asserts a response without a
// segments array yields HasConfidence=false so the signal stage is skipped.
func TestTranscribeBytesNoSegmentsNoConfidence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"text":"hello"}`))
	}))
	defer srv.Close()

	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	tr, err := TranscribeBytes(context.Background(), srv.URL+"/asr", srv.Client(), engine,
		[]byte{0x01, 0x00, 0x02, 0x00}, "pcm_s16le", "", "", false)
	require.NoError(t, err)
	require.False(t, tr.HasConfidence)
}

func TestTranscribeBytesForwardsInitialPromptAsNativePromptToo(t *testing.T) {
	var gotInitial, gotPrompt string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotInitial = r.URL.Query().Get("initial_prompt")
		gotPrompt = r.URL.Query().Get("prompt")
		_, _ = w.Write([]byte(`{"text":"ok"}`))
	}))
	defer srv.Close()
	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	_, err := TranscribeBytes(context.Background(), srv.URL+"/asr?output=json", srv.Client(), engine,
		[]byte{0x01, 0x00, 0x02, 0x00}, "pcm_s16le", "en", "Technical glossary: Vrooli, Qdrant", false)
	require.NoError(t, err)
	require.Equal(t, "Technical glossary: Vrooli, Qdrant", gotInitial)
	require.Equal(t, "Technical glossary: Vrooli, Qdrant", gotPrompt,
		"native whisper.cpp /inference consumes query-promoted multipart field prompt, not initial_prompt")
}

func TestManagedPromptStaysInBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("prompt") || r.URL.Query().Has("initial_prompt") || r.PostFormValue("initial_prompt") != "Vrooli" {
			t.Error("expected body-only dictionary")
		}
		_, _ = w.Write([]byte(`{"text":"ok"}`))
	}))
	defer srv.Close()
	engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
	_, err := transcribeBytes(context.Background(), srv.URL+"/asr?output=json", srv.Client(), whisperTransport{managed: activityedge.NewWhisperInferenceClient(t.TempDir())}, engine, []byte{1, 0, 2, 0}, "pcm_s16le", "en", "Vrooli", false)
	require.NoError(t, err)
}

func TestConfidenceRequiresCompleteSegmentSignals(t *testing.T) {
	for _, tc := range []struct {
		name, last string
		complete   bool
	}{
		{"explicit zero", `"avg_logprob":0,"no_speech_prob":0`, true},
		{"missing logprob", `"no_speech_prob":0.2`, false},
		{"missing probability", `"avg_logprob":-1`, false},
		{"null probability", `"avg_logprob":-1,"no_speech_prob":null`, false},
		{"invalid probability", `"avg_logprob":-1,"no_speech_prob":1.01`, false},
		{"invalid logprob", `"avg_logprob":1,"no_speech_prob":0.3`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"text":"go","segments":[{"no_speech_prob":0.8,"avg_logprob":-2},{`+tc.last+`,"words":[{"word":"go","start":0,"end":0.25}]}]}`)
			}))
			defer srv.Close()
			engine := audioformat.New(audioformat.WithFfmpegProbe(func() bool { return false }))
			tr, err := TranscribeBytes(context.Background(), srv.URL+"/asr?output=json", srv.Client(), engine, []byte{1, 0, 2, 0}, "pcm_s16le", "en", "", false)
			require.NoError(t, err)
			require.Equal(t, "go", tr.Text)
			require.Len(t, tr.Words, 1)
			require.Equal(t, tc.complete, tr.HasConfidence)
			if tc.complete {
				require.Equal(t, 0.4, tr.NoSpeechProb)
				require.Equal(t, -1.0, tr.AvgLogProb)
			} else {
				require.Zero(t, tr.NoSpeechProb)
				require.Zero(t, tr.AvgLogProb)
			}
		})
	}
}
