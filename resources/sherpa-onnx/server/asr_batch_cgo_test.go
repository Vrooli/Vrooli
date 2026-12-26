//go:build cgo && sherpa_onnx

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeOfflineDecodesSyntheticSilence(t *testing.T) {
	for _, fixture := range []struct {
		name, directory, kind, featureDim string
	}{
		{"CTC", "testdata/offline-ctc", "nemo_ctc", "80"},
		{"TDT", "testdata/offline-tdt", "transducer", "128"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			t.Setenv("SHERPA_ONNX_OFFLINE_FEATURE_DIM", fixture.featureDim)
			checkNativeOfflineTranscript(t, fixture.directory, fixture.kind, "")
		})
	}
}

func checkNativeOfflineTranscript(t *testing.T, directory, kind, expected string) {
	t.Helper()
	engine, err := newOfflineSTT(directory, kind)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	handler := newSpeechServiceHandler(nil, nil, nil, nil, engine)
	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz/offline-stt", nil))
	var identity struct {
		Composition string `json:"composition_sha256"`
	}
	if health.Code != http.StatusOK || json.Unmarshal(health.Body.Bytes(), &identity) != nil || len(identity.Composition) != 64 {
		t.Fatalf("unexpected native readiness: %d %s", health.Code, health.Body)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", bytes.NewReader(make([]byte, streamingSampleRate*2)))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Sherpa-Composition-SHA256", identity.Composition)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	var transcript struct {
		Text        *string `json:"text"`
		Composition string  `json:"composition_sha256"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &transcript) != nil ||
		transcript.Text == nil || *transcript.Text != expected || transcript.Composition != identity.Composition {
		t.Fatalf("unexpected native decode: %d %s", response.Code, response.Body)
	}
}

func TestNativeOfflineRejectsCompositionMismatchBeforeLoading(t *testing.T) {
	t.Setenv("SHERPA_ONNX_OFFLINE_FEATURE_DIM", "80")
	t.Setenv("SHERPA_ONNX_OFFLINE_COMPOSITION_SHA256", strings.Repeat("0", 64))
	directory := t.TempDir()
	// Deliberately invalid graph bytes. The identity check must run before
	// they can reach the native loader.
	for _, name := range []string{"model.int8.onnx", "tokens.txt"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	engine, err := newOfflineSTT(directory, "nemo_ctc")
	if engine != nil {
		engine.Close()
	}
	if engine != nil || err == nil || !strings.Contains(err.Error(), "offline model composition mismatch") {
		t.Fatalf("unexpected load result %v, %v", engine, err)
	}
}

func TestNativeOfflineTDTEmitsDecodedToken(t *testing.T) {
	t.Setenv("SHERPA_ONNX_OFFLINE_FEATURE_DIM", "128")
	dir := t.TempDir()
	for _, file := range []string{"encoder.int8.onnx", "decoder.int8.onnx", "joiner.int8.onnx", "tokens.txt"} {
		input := file
		if file == "joiner.int8.onnx" {
			input = "emit-token.onnx"
		}
		data, err := os.ReadFile(filepath.Join("testdata/offline-tdt", input))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	checkNativeOfflineTranscript(t, dir, "transducer", "a")
}
