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

func TestLocalDetectPassesValidatedCalibration(t *testing.T) {
	calibration := filepath.Join(t.TempDir(), "calibration.json")
	if err := os.WriteFile(calibration, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "prosedetect")
	script := "#!/bin/sh\n" +
		`[ "$1" = "score" ] && [ "$2" = "--calibration" ] && [ "$3" = "$PROSEDETECT_TEST_CALIBRATION" ] || exit 7` + "\n" +
		"cat >/dev/null\n" +
		`printf '%s\n' '{"ai_likelihood":0.2,"band":"human","confident":true,"reliability":"fitted"}'` + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROSEDETECT_BIN", path)
	t.Setenv("PROSEDETECT_CALIBRATION", calibration)
	t.Setenv("PROSEDETECT_TEST_CALIBRATION", calibration)
	got := LocalDetect(context.Background(), "some prose long enough to score")
	if got.Status != "complete" || !strings.Contains(got.Detail, "fitted") {
		t.Fatalf("unexpected result %#v", got)
	}
}

func TestLocalDetectRejectsUnavailableCalibration(t *testing.T) {
	t.Setenv("PROSEDETECT_BIN", stubBinary(t, `{"ai_likelihood":0.2,"band":"human","confident":true,"reliability":"fitted"}`))
	t.Setenv("PROSEDETECT_CALIBRATION", filepath.Join(t.TempDir(), "missing.json"))
	got := LocalDetect(context.Background(), "some prose long enough to score")
	if got.Status != "error" || !strings.Contains(got.Detail, "calibration") {
		t.Fatalf("expected invalid calibration error, got %#v", got)
	}
}

// writeShippedCalibration lays a fitted calibration in the directory beside a
// stub binary, which is where calibrationPath looks when no override is set.
func writeShippedCalibration(t *testing.T, binary string) string {
	t.Helper()
	dir := filepath.Join(filepath.Dir(binary), "calibrations")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ShippedCalibrationFile)
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// assertCalibrationArgBinary writes a stub that fails unless it is invoked with
// --calibration <want>, proving which calibration the adapter chose.
func assertCalibrationArgBinary(t *testing.T, wantEnv string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prosedetect")
	script := "#!/bin/sh\n" +
		`[ "$1" = "score" ] && [ "$2" = "--calibration" ] && [ "$3" = "$` + wantEnv + `" ] || exit 7` + "\n" +
		"cat >/dev/null\n" +
		`printf '%s\n' '{"ai_likelihood":0.2,"band":"human","confident":true,"reliability":"fitted"}'` + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLocalDetectUsesCalibrationShippedBesideTheBinary(t *testing.T) {
	path := assertCalibrationArgBinary(t, "PROSEDETECT_TEST_CALIBRATION")
	shipped := writeShippedCalibration(t, path)
	t.Setenv("PROSEDETECT_BIN", path)
	t.Setenv("PROSEDETECT_CALIBRATION", "") // no override: the shipped file is used
	t.Setenv("PROSEDETECT_TEST_CALIBRATION", shipped)
	got := LocalDetect(context.Background(), "some prose long enough to score")
	if got.Status != "complete" {
		t.Fatalf("shipped calibration was not used, got %#v", got)
	}
}

func TestLocalDetectExplicitCalibrationBeatsTheShippedOne(t *testing.T) {
	path := assertCalibrationArgBinary(t, "PROSEDETECT_TEST_CALIBRATION")
	writeShippedCalibration(t, path) // present, but the override must win
	explicit := filepath.Join(t.TempDir(), "explicit.json")
	if err := os.WriteFile(explicit, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROSEDETECT_BIN", path)
	t.Setenv("PROSEDETECT_CALIBRATION", explicit)
	t.Setenv("PROSEDETECT_TEST_CALIBRATION", explicit)
	got := LocalDetect(context.Background(), "some prose long enough to score")
	if got.Status != "complete" {
		t.Fatalf("explicit calibration did not win, got %#v", got)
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
