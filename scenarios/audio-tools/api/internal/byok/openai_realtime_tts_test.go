package byok

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/ai/ttschain"
	"audio-tools/internal/audio"
	"audio-tools/testsupport/testutil/vendorws"
)

const (
	realtimeTestSession = `{"type":"session.created","session":{"type":"realtime","model":"gpt-realtime-2.1-mini"}}`
	realtimeTestStart   = `{"type":"response.created","response":{"id":"resp_1","audio":{"output":{"voice":"alloy","format":{"type":"audio/pcm","rate":24000}}}}}`
	realtimeTestAudio   = `{"type":"response.output_audio.delta","response_id":"resp_1","item_id":"item_1","delta":"AAECAw=="}`
	realtimeTestEnd     = `{"type":"response.output_audio.done","response_id":"resp_1","item_id":"item_1"}`
	realtimeTestDone    = `{"type":"response.done","response":{"id":"resp_1","status":"completed","output":[{"id":"item_1","type":"message","role":"assistant","content":[{"type":"output_audio"}]}]}}`
)

func TestOpenAIRealtimeTTSProtocol(t *testing.T) {
	chunk := strings.Replace(realtimeTestAudio, "AAECAw==", base64.StdEncoding.EncodeToString(make([]byte, 128<<10)), 1)
	oversized := []string{realtimeTestStart}
	for i := 0; i < (realtimeSpeechBytes/(128<<10))+1; i++ {
		oversized = append(oversized, chunk)
	}
	busy := make([]string, realtimeEventCount)
	for i := range busy {
		busy[i] = `{"type":"rate_limits.updated"}`
	}
	for _, tc := range []struct {
		name, errorMessage string
		events             []string
	}{
		{"complete", "", []string{realtimeTestStart, realtimeTestAudio, realtimeTestEnd, realtimeTestDone}},
		{"malformed JSON", "malformed", []string{"{"}},
		{"provider error", "provider rejected", []string{`{"type":"error","error":{"message":"upstream echo"}}`}},
		{"wrong format", "invalid response creation", []string{strings.Replace(realtimeTestStart, "24000", "16000", 1)}},
		{"audio before response", "inconsistent audio event", []string{realtimeTestAudio}},
		{"alien audio", "inconsistent audio event", []string{realtimeTestStart, strings.Replace(realtimeTestAudio, "resp_1", "resp_2", 1)}},
		{"late audio", "inconsistent audio event", []string{realtimeTestStart, realtimeTestAudio, realtimeTestEnd, realtimeTestAudio}},
		{"invalid base64", "invalid or oversized audio", []string{realtimeTestStart, strings.Replace(realtimeTestAudio, "AAECAw==", ":", 1)}},
		{"over output limit", "invalid or oversized audio", oversized},
		{"over frame limit", "stream ended without completion", []string{strings.Repeat(" ", realtimeEventBytes+1)}},
		{"over event count", "too many provider events", busy},
		{"missing terminal", "stream ended", []string{realtimeTestStart, realtimeTestAudio, realtimeTestEnd}},
		{"provider cancellation", "provider did not complete", []string{realtimeTestStart, realtimeTestAudio, realtimeTestEnd, strings.Replace(realtimeTestDone, "completed", "cancelled", 1)}},
		{"odd bytes", "provider did not complete", []string{realtimeTestStart, strings.Replace(realtimeTestAudio, "AAECAw==", "AQ==", 1), realtimeTestEnd, realtimeTestDone}},
		{"missing audio completion", "provider did not complete", []string{realtimeTestStart, realtimeTestAudio, realtimeTestDone}},
		{"wrong final item", "unexpected completed output", []string{realtimeTestStart, realtimeTestAudio, realtimeTestEnd, strings.Replace(realtimeTestDone, "item_1", "item_2", 1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := make([]vendorws.Frame, 0, len(tc.events))
			for _, event := range tc.events {
				script = append(script, vendorws.Frame{Text: event})
			}
			server := vendorws.NewOpenAIRealtimeServer(vendorws.Options{
				Prelude: []vendorws.Frame{{Text: realtimeTestSession}}, WaitForFrames: 1, Script: script,
			})
			defer server.Close()
			adapter := NewOpenAIRealtimeTTS()
			adapter.Endpoint = "ws" + strings.TrimPrefix(server.URL, "http")
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			res, err := adapter.Synthesize(ctx, "fixture", ttschain.Request{Text: "read me", ResponseFormat: "wav"})
			if tc.errorMessage != "" {
				require.ErrorContains(t, err, tc.errorMessage)
				require.NotContains(t, err.Error(), "upstream echo")
				require.Nil(t, res)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "gpt-realtime-2.1-mini", res.ModelID)
			require.Equal(t, []byte{0, 1, 2, 3}, res.Audio[44:])
		})
	}
}

func TestOpenAIRealtimeTTSRejectsInvalidInputsBeforeDial(t *testing.T) {
	adapter := NewOpenAIRealtimeTTS()
	require.Equal(t, "openai-tts", adapter.ID())
	require.False(t, adapter.IsAvailable(context.Background(), ""))
	require.True(t, adapter.IsAvailable(context.Background(), "fixture"))
	require.False(t, adapter.StreamingCapability())
	stream, err := adapter.SynthesizeStreaming(context.Background(), "fixture", ttschain.Request{})
	require.NoError(t, err)
	require.Nil(t, stream)

	for _, tc := range []struct {
		key, text, voice, format, message string
		speed                             float64
	}{
		{message: "missing API key"},
		{key: "fixture", text: " ", message: "Unicode characters"},
		{key: "fixture", text: strings.Repeat("ç", 4097), message: "Unicode characters"},
		{key: "fixture", text: "read me", speed: 0.25, message: "speed"},
		{key: "fixture", text: "read me", format: "aac", message: "unsupported output"},
		{key: "fixture", text: "read me", voice: "voice.masculine.warm", format: "wav", message: "selected voice"},
		{key: "fixture", text: "read me", voice: "voice.feminine.neutral", format: "wav", message: "selected voice"},
	} {
		// Empty URL ensures success cannot come from an accidental internet connection.
		adapter.Endpoint = ""
		res, err := adapter.Synthesize(context.Background(), tc.key, ttschain.Request{
			Text: tc.text, Voice: tc.voice, Speed: tc.speed, ResponseFormat: tc.format,
		})
		require.ErrorContains(t, err, tc.message)
		require.Nil(t, res)
	}
}

func TestOpenAIRealtimeTTSPreservesAuthFailureAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "private provider detail", http.StatusUnauthorized)
	}))
	defer server.Close()
	adapter := NewOpenAIRealtimeTTS()
	adapter.Endpoint = "ws" + strings.TrimPrefix(server.URL, "http")
	req := ttschain.Request{Text: "read me", ResponseFormat: "wav"}
	res, err := adapter.Synthesize(context.Background(), "fixture", req)
	require.Nil(t, res)
	require.ErrorContains(t, err, "HTTP 401")
	require.NotContains(t, err.Error(), "private provider detail")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = adapter.Synthesize(ctx, "fixture", req)
	require.True(t, errors.Is(err, context.Canceled))
}

func TestOpenAIRealtimeTTSFormatRequiresFFmpegWhenUnavailable(t *testing.T) {
	if audio.HasFfmpeg() {
		t.Skip("host has ffmpeg")
	}
	a := NewOpenAIRealtimeTTS()
	a.Endpoint = ""
	_, err := a.Synthesize(context.Background(), "fixture", ttschain.Request{Text: "read me"})
	require.ErrorContains(t, err, "ffmpeg")
}
