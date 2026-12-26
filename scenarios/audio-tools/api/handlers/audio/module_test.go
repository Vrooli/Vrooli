package audio

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"

	intaudio "audio-tools/internal/audio"
	"audio-tools/internal/audioformat"
	"audio-tools/testsupport/testutil/mocks"

	audiov1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/audio"
	audioconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/audio/audio_v1connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
)

func newLimitedClient(t *testing.T, maxRequestBytes int) audioconnect.AudioProcessingServiceClient {
	t.Helper()
	mod := ModuleWithLimit(&mocks.FakeLogger{}, maxRequestBytes)
	r := mux.NewRouter()
	mod.Mount(r)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return audioconnect.NewAudioProcessingServiceClient(http.DefaultClient, srv.URL)
}

// TestModuleRejectsOversizedRequest proves the transport ceiling in front of
// the whole transform surface. Without it Connect buffers an unbounded unary
// body in process memory before the handler can validate anything.
func TestModuleRejectsOversizedRequest(t *testing.T) {
	const limit = 256
	c := newLimitedClient(t, limit)

	// ~1 KiB of audio expands past the 256-byte wire ceiling once encoded.
	_, err := c.Transcode(context.Background(), connect.NewRequest(&audiov1.TranscodeRequest{
		Audio:        make([]byte, 1024),
		OutputFormat: 1,
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err), "got: %v", err)
}

// TestModuleBelowLimitStillReachesHandler keeps the ceiling from silently
// becoming a functional regression: a small request must still reach the
// handler and fail on its own validation, not on transport size.
func TestModuleBelowLimitStillReachesHandler(t *testing.T) {
	c := newLimitedClient(t, 4096)

	_, err := c.Transcode(context.Background(), connect.NewRequest(&audiov1.TranscodeRequest{}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "got: %v", err)
}

func TestModuleWithLimitRequiresPositiveLimit(t *testing.T) {
	require.Panics(t, func() { ModuleWithLimit(&mocks.FakeLogger{}, 0) })
}

func TestTransformLimitsRejectAmplificationAndAggregateSplit(t *testing.T) {
	if !intaudio.HasFfmpeg() || !intaudio.HasFfprobe() {
		t.Skip("FFmpeg and ffprobe required")
	}
	const limit = 32 << 10
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	ctx := context.Background()
	router := mux.NewRouter()
	ModuleWithLimits(&mocks.FakeLogger{}, Limits{RequestBytes: 128 << 10, OutputBytes: limit, Concurrent: 1, Timeout: 5 * time.Second}).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := audioconnect.NewAudioProcessingServiceClient(server.Client(), server.URL)

	encode := func(pcm []byte) []byte {
		t.Helper()
		data := audioformat.WAVFromPCM16Mono(pcm, 16000)
		flac, err := intaudio.TranscodeWithInput(ctx, data, "wav", "flac", 0, 0, 0)
		require.NoError(t, err)
		require.Less(t, len(flac), limit, "fixture input must fit the output allowance")
		return flac
	}
	exactPCM := make([]byte, limit)
	compressed := encode(exactPCM)
	transcode := func(data []byte) (*connect.Response[audiov1.TranscodeResponse], error) {
		return client.Transcode(ctx, connect.NewRequest(&audiov1.TranscodeRequest{
			Audio: data, InputFormat: commonv1.AudioFormat_AUDIO_FORMAT_FLAC, OutputFormat: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE,
		}))
	}
	exact, err := transcode(compressed)
	require.NoError(t, err)
	require.Equal(t, exactPCM, exact.Msg.GetAudio())
	tooLarge := encode(make([]byte, limit+2))
	amplified, err := transcode(tooLarge)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	require.Nil(t, amplified)
	require.ErrorContains(t, err, "output exceeds its byte limit")
	merged, err := client.Merge(ctx, connect.NewRequest(&audiov1.MergeRequest{
		Sources: []*audiov1.MergeSource{{Audio: compressed, Format: commonv1.AudioFormat_AUDIO_FORMAT_FLAC},
			{Audio: compressed, Format: commonv1.AudioFormat_AUDIO_FORMAT_FLAC}},
		OutputFormat: commonv1.AudioFormat_AUDIO_FORMAT_WAV, CrossfadeSeconds: 0.2,
	}))
	if err == nil {
		t.Fatalf("oversized mix produced %d bytes", len(merged.Msg.GetAudio()))
	}
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err), "%v", err)
	require.Nil(t, merged)

	// Every independent chunk fits. The sum of their audio and headers does
	// not, so the server rejects the response and sends no partial split.
	wav := audioformat.WAVFromPCM16Mono(make([]byte, 32000), 16000)
	split, err := client.Split(ctx, connect.NewRequest(&audiov1.SplitRequest{
		Audio: wav, Format: commonv1.AudioFormat_AUDIO_FORMAT_WAV,
		OutputFormat: commonv1.AudioFormat_AUDIO_FORMAT_WAV, ChunkSeconds: .25,
	}))
	require.NoError(t, err)
	require.Len(t, split.Msg.GetChunks(), 4)
	for _, chunk := range split.Msg.GetChunks() {
		require.Equal(t, []byte("RIFF"), chunk.GetAudio()[:4])
		require.InDelta(t, .25, chunk.GetDurationSeconds(), 0.00001)
	}
	wav = audioformat.WAVFromPCM16Mono(make([]byte, 64000), 16000)
	split, err = client.Split(ctx, connect.NewRequest(&audiov1.SplitRequest{
		Audio: wav, Format: commonv1.AudioFormat_AUDIO_FORMAT_WAV,
		OutputFormat: commonv1.AudioFormat_AUDIO_FORMAT_WAV, ChunkSeconds: .25,
	}))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	require.Nil(t, split)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries, "requests must leave no input or output temporary files")
	_, err = transcode(compressed)
	require.NoError(t, err, "a new request must receive fresh output allowance")
}

func TestTransformAdmissionRefusesBeforeDecodeAndReleasesStalledUpload(t *testing.T) {
	limits := Limits{RequestBytes: 4096, OutputBytes: 4096, Concurrent: 1, Timeout: time.Second}
	router := mux.NewRouter()
	ModuleWithLimits(&mocks.FakeLogger{}, limits).Mount(router)
	heldRead := make(chan struct{})
	rejectedRead := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Fixture-Request") {
		case "held":
			r.Body = &signalBody{ReadCloser: r.Body, read: heldRead}
		case "blocked":
			r.Body = &signalBody{ReadCloser: r.Body, read: rejectedRead}
		}
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	conn, err := net.DialTimeout("tcp", server.Listener.Addr().String(), time.Second)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(4*time.Second)))
	_, err = fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nContent-Length: 32\r\nX-Fixture-Request: held\r\n\r\n{",
		audioconnect.AudioProcessingServiceTranscodeProcedure, server.Listener.Addr().String())
	require.NoError(t, err)
	select {
	case <-heldRead:
	case <-time.After(3 * time.Second):
		t.Fatal("fixture never began its held request")
	}

	request, err := http.NewRequest(http.MethodPost, server.URL+audioconnect.AudioProcessingServiceTranscodeProcedure, strings.NewReader("{}"))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Fixture-Request", "blocked")
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	payload, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	response.Body.Close()
	require.Equal(t, http.StatusTooManyRequests, response.StatusCode)
	require.Equal(t, "1", response.Header.Get("Retry-After"))
	require.Contains(t, string(payload), "resource_exhausted")
	select {
	case <-rejectedRead:
		t.Fatal("saturated request body reached the Connect decoder")
	default:
	}

	expired, err := http.ReadResponse(bufio.NewReader(conn), nil)
	require.NoError(t, err, "the per-route deadline must terminate the held upload")
	expired.Body.Close()
	client := audioconnect.NewAudioProcessingServiceClient(server.Client(), server.URL)
	_, err = client.Transcode(context.Background(), connect.NewRequest(&audiov1.TranscodeRequest{}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a new request must reach validation after expiry")
}

type signalBody struct {
	io.ReadCloser
	read chan struct{}
	once sync.Once
}

func (b *signalBody) Read(data []byte) (int, error) {
	b.once.Do(func() { close(b.read) })
	return b.ReadCloser.Read(data)
}
