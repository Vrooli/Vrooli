package generation

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"brand-manager/internal/generation"
)

type recordingWriter struct{ prompt string }

func (m *recordingWriter) GenerateText(_ context.Context, r generation.TextRequest) (generation.TextResponse, error) {
	m.prompt = r.Prompt
	return generation.TextResponse{Text: "Be direct."}, nil
}
func TestVoiceSuggestion(t *testing.T) {
	m := &recordingWriter{}
	h := voiceHandler(m)
	for _, test := range []struct {
		body   string
		status int
	}{{"{}", 400}, {`{"name":"Kelp","story":"Sea gardens"}`, 200}} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/", strings.NewReader(test.body)))
		if w.Code != test.status {
			t.Fatalf("got %d", w.Code)
		}
		if test.status == 400 && m.prompt != "" {
			t.Fatal("Empty brief sent to model")
		}
		if test.status == 200 && (!strings.Contains(m.prompt, "Sea gardens") || !strings.Contains(w.Body.String(), "Be direct.")) {
			t.Fatal("lost brief or suggestion")
		}
	}
}

type failedWriter struct{ err error }

func (m failedWriter) GenerateText(context.Context, generation.TextRequest) (generation.TextResponse, error) {
	return generation.TextResponse{Text: "  "}, m.err
}

func TestVoiceFailures(t *testing.T) {
	for _, tc := range []struct {
		cause  error
		status int
		code   string
	}{
		{nil, 502, "empty_suggestion"},
		{context.DeadlineExceeded, 504, "voice_timeout"},
		{errors.New("private upstream details"), 503, "voice_unavailable"},
	} {
		w := httptest.NewRecorder()
		voiceHandler(failedWriter{tc.cause})(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"Kelp"}`)))
		var resp struct {
			Code       string
			Suggestion string
		}
		if json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Code != tc.code || w.Code != tc.status || resp.Suggestion != "" || strings.Contains(w.Body.String(), "private upstream details") {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
}
