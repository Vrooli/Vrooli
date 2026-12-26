package bootstrap

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDuplexOllamaTimeoutDefaultAndClamp(t *testing.T) {
	t.Setenv("AUDIO_DUPLEX_OLLAMA_TIMEOUT_MS", "")
	if got := duplexOllamaTimeout(); got != 100*time.Millisecond {
		t.Fatalf("default timeout = %v, want 100ms", got)
	}
	t.Setenv("AUDIO_DUPLEX_OLLAMA_TIMEOUT_MS", "600")
	if got := duplexOllamaTimeout(); got != 600*time.Millisecond {
		t.Fatalf("explicit timeout = %v, want 600ms", got)
	}
	for _, bad := range []string{"10", "999999", "not-a-number"} {
		t.Setenv("AUDIO_DUPLEX_OLLAMA_TIMEOUT_MS", bad)
		if got := duplexOllamaTimeout(); got != 100*time.Millisecond {
			t.Fatalf("invalid timeout %q produced %v, want 100ms default", bad, got)
		}
	}
}

func TestWarmLocalDuplexTTSUsesStreamingEndpoint(t *testing.T) {
	var got map[string]any
	path := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "audio/pcm")
		_, _ = w.Write([]byte{0, 0, 1, 0, 2, 0})
	}))
	defer srv.Close()
	warmLocalDuplexTTS(t.Context(), srv.URL, noopDuplexLogger{})
	if path != "/v1/audio/speech" {
		t.Fatalf("warm-up path = %q", path)
	}
	if got["voice"] != "af_bella" || got["stream"] != true || got["response_format"] != "pcm" || got["model"] != "kokoro" {
		t.Fatalf("warm-up payload = %#v", got)
	}
}

func TestWarmLocalDuplexTTSUnavailableDoesNotPanic(t *testing.T) {
	warmLocalDuplexTTS(t.Context(), "http://127.0.0.1:1", noopDuplexLogger{})
}

type noopDuplexLogger struct{}

func (noopDuplexLogger) Printf(string, ...any) {}
