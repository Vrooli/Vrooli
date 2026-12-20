package inspection

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stubBinary writes an executable that ignores stdin and prints a fixed reading,
// so the test exercises the adapter without the real detector or a model.
func stubBinary(t *testing.T, reading string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prosedetect")
	script := "#!/bin/sh\ncat >/dev/null\ncat <<'JSON'\n" + reading + "\nJSON\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLocalDetectReadsACalibrationResult(t *testing.T) {
	t.Setenv("PROSEDETECT_BIN", stubBinary(t, `{"ai_likelihood":0.12,"band":"human","confident":true,"reliability":"fitted"}`))
	got := LocalDetect(context.Background(), "some prose long enough to score")
	if got.Status != "complete" || !strings.Contains(got.Summary, "88%") || !strings.Contains(got.Detail, "fitted") {
		t.Fatalf("unexpected result %#v", got)
	}
}

func TestLocalDetectAbstainsOnShortText(t *testing.T) {
	t.Setenv("PROSEDETECT_BIN", stubBinary(t, `{"ai_likelihood":0.5,"band":"unknown","confident":false}`))
	got := LocalDetect(context.Background(), "hi")
	if got.Status != "complete" || !strings.Contains(got.Summary, "Too short") {
		t.Fatalf("unexpected result %#v", got)
	}
}

func TestLocalDetectUnavailableWithoutBinary(t *testing.T) {
	t.Setenv("PROSEDETECT_BIN", "")
	t.Setenv("PATH", t.TempDir()) // no prosedetect on PATH
	t.Chdir(t.TempDir())          // no repository build to discover either
	got := LocalDetect(context.Background(), "text")
	if got.Status != "unavailable" {
		t.Fatalf("expected unavailable, got %#v", got)
	}
}

func TestAnalyzeRunsLocalDetectorWithoutConsent(t *testing.T) {
	t.Setenv("PROSEDETECT_BIN", stubBinary(t, `{"ai_likelihood":0.2,"band":"human","confident":true,"reliability":"prior"}`))
	mux := http.NewServeMux()
	RegisterConfigured(mux, Config{Detectors: nil})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/inspection/analyze",
		strings.NewReader(`{"text":"A paragraph long enough to be scored by the local detector."}`))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":"prosedetect"`) {
		t.Fatalf("local detector did not run without consent: %d %s", w.Code, w.Body.String())
	}
}
