package byok

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/providercatalog"
)

func TestOpenAIWhisperContract(t *testing.T) {
	a := NewOpenAIWhisperSTT()
	if a.ID() != "openai-whisper" {
		t.Fatalf("ID: %s", a.ID())
	}
	if a.Model() != "whisper-1" {
		t.Fatalf("Model: %s", a.Model())
	}
	if a.IsAvailable(context.Background(), "") {
		t.Fatalf("empty key must be unavailable")
	}
	if !a.IsAvailable(context.Background(), "sk-test") {
		t.Fatalf("non-empty key must be available")
	}
	if a.StreamingCapability() {
		t.Fatalf("whisper-1 has no streaming")
	}
}

func TestOpenAIWhisperTranscribeSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			http.Error(w, "missing auth", http.StatusUnauthorized)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil ||
			r.FormValue("language") != "en" || r.FormValue("model") != "whisper-1" ||
			len(r.Form["languages[]"]) != 0 {
			t.Error("legacy catalog protocol must send Whisper's singular language field")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"text":"hello world"}`))
	}))
	defer srv.Close()

	declared, ok := providercatalog.ByID("openai-whisper")
	if !ok {
		t.Fatal("missing stable provider declaration")
	}
	declared.BYOKAdapterID = "stt.openai-whisper-v1"
	registry, err := NewRegistriesForProviders([]providercatalog.Provider{declared})
	if err != nil {
		t.Fatalf("legacy fixture catalog: %v", err)
	}
	a := registry.STT[declared.ID].(*OpenAIFileSTT)
	a.Endpoint = srv.URL

	res, err := a.Transcribe(context.Background(), "sk-test", sttchain.Request{
		Audio: []byte("audio-bytes"), Format: "wav", Language: "en",
	})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if res.Text != "hello world" {
		t.Fatalf("text: %q", res.Text)
	}
}

func TestOpenAIWhisperTranscribeMissingKey(t *testing.T) {
	a := NewOpenAIWhisperSTT()
	if _, err := a.Transcribe(context.Background(), "", sttchain.Request{}); err == nil {
		t.Fatalf("expected missing-key rejection")
	}
}

func TestOpenAIWhisperTranscribeUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	a := NewOpenAIWhisperSTT()
	a.Endpoint = srv.URL
	_, err := a.Transcribe(context.Background(), "sk-test", sttchain.Request{Audio: []byte("x"), Format: "wav"})
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected 429 error, got %v", err)
	}
}

func TestOpenAIWhisperBoundsSuccessfulResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"text":"` + strings.Repeat("x", maxOpenAIWhisperResponseBytes) + `"}`))
	}))
	defer srv.Close()
	a := NewOpenAIWhisperSTT()
	a.Endpoint = srv.URL
	_, err := a.Transcribe(context.Background(), "sk-test", sttchain.Request{Audio: []byte("x"), Format: "wav"})
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("Transcribe() error = %v, want bounded-response error", err)
	}
}

func TestOpenAIFileUploadRequiresSupportedContainer(t *testing.T) {
	for _, tc := range []struct {
		name, format, filename string
		audio                  []byte
	}{
		{name: "AAC in M4A", format: "aac", filename: "audio.m4a", audio: []byte("\x00\x00\x00\x18ftypM4A ")},
		{name: "Opus in Ogg", format: "opus", filename: "audio.ogg", audio: []byte("OggS")},
		{name: "Opus in WebM", format: "opus", filename: "audio.webm", audio: []byte{0x1a, 0x45, 0xdf, 0xa3}},
		{name: "raw AAC", format: "aac", audio: []byte{0xff, 0xf1}},
		{name: "raw Opus", format: "opus", audio: []byte{0xfa, 0xff}},
		{name: "incomplete PCM sample", format: "pcm", audio: []byte{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, filename, err := openAIFileUpload(tc.format, tc.audio)
			if tc.filename == "" {
				if err == nil {
					t.Fatal("unsupported input was accepted")
				}
				return
			}
			if err != nil || filename != tc.filename || string(payload) != string(tc.audio) {
				t.Fatalf("upload = %q, %q, %v", payload, filename, err)
			}
		})
	}
}

func TestOpenAITranscribeDistinguishesEmptySpeechFromMissingText(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		wantError  bool
	}{
		{name: "valid silent recording", body: `{"text":"","languages":[]}`},
		{name: "missing text", body: `{"languages":[]}`, wantError: true},
		{name: "null text", body: `{"text":null,"languages":[]}`, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			a := NewOpenAITranscribeSTT()
			a.Endpoint, a.Doer = srv.URL, srv.Client()
			result, err := a.Transcribe(context.Background(), "fixture", sttchain.Request{
				Audio: []byte{0, 0}, Format: "pcm_s16le", Language: "fr",
			})
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), "missing transcription text") {
					t.Fatalf("expected missing-text error, got %v", err)
				}
				return
			}
			if err != nil || result.Text != "" || result.DetectedLanguage != "" {
				t.Fatalf("empty successful transcription = %#v, %v", result, err)
			}
		})
	}
}
