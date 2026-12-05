//go:build cgo && sherpa_onnx

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKokoroRejectsIncompleteModelBeforeNativeLoad(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SHERPA_ONNX_MODEL_DIR", dir)
	t.Setenv("SHERPA_ONNX_KOKORO_MODEL", "model.int8.onnx")
	t.Setenv("SHERPA_ONNX_KOKORO_VOICES", "voices.bin")
	t.Setenv("SHERPA_ONNX_KOKORO_TOKENS", "tokens.txt")

	for _, name := range []string{"model.int8.onnx", "voices.bin", "tokens.txt"} {
		_, err := newEngineFromEnv()
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("missing %s returned %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
		_, err = newEngineFromEnv()
		if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "nonempty regular file") {
			t.Fatalf("empty %s returned %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
