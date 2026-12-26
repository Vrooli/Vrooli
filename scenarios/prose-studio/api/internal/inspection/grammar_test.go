package inspection

import (
	"context"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

func TestGrammarUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	got := grammarFindings(context.Background(), "She go.")
	if len(got) != 1 || got[0].ID != "grammar-unavailable" {
		t.Fatalf("expected unavailable: %+v", got)
	}
}

func TestGrammarLiveInspection(t *testing.T) {
	if _, err := exec.LookPath("harper-cli"); err != nil {
		t.Skip("harper-cli not installed")
	}
	h := New()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/inspection/analyze", strings.NewReader(`{"text":"First line.\nShe go to the store."}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"grammar-scope"`) || !strings.Contains(w.Body.String(), `"evidence":"go"`) || !strings.Contains(w.Body.String(), `"line":2`) {
		t.Fatalf("grammar missing: %d %s", w.Code, w.Body.String())
	}
}
