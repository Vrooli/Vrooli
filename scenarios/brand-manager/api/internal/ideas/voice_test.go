package ideas

import (
	"brand-manager/internal/generation"
	"context"
	"net/http/httptest"
	"strings"
	"testing"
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
