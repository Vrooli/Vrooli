package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// resolveStreamingModelFile supports Sherpa model archives that use either
// the dated upstream filenames or the generic encoder.onnx/decoder.onnx/
// joiner.onnx layout. An explicit path always wins; the caller remains
// responsible for reporting a missing or invalid override.
func resolveStreamingModelFile(modelDir, override, preferredName string, alternateNames ...string) string {
	if override != "" {
		return override
	}
	for _, name := range append([]string{preferredName}, alternateNames...) {
		path := filepath.Join(modelDir, name)
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return filepath.Join(modelDir, preferredName)
}

// streamingComposition hashes the selected model bytes by role. Paths and
// extraction locations do not contribute to the digest.
func streamingComposition(encoder, decoder, joiner, tokens, punctuation string) (string, error) {
	composition := sha256.New()
	assets := []struct{ role, path string }{
		{"encoder", encoder}, {"decoder", decoder}, {"joiner", joiner},
		{"tokens", tokens}, {"punctuation", punctuation},
	}
	for _, asset := range assets {
		file, err := os.Open(asset.path)
		if err != nil {
			return "", fmt.Errorf("fingerprint streaming %s: %w", asset.role, err)
		}
		digest := sha256.New()
		_, err = io.Copy(digest, file)
		file.Close()
		if err != nil {
			return "", fmt.Errorf("fingerprint streaming %s: %w", asset.role, err)
		}
		fmt.Fprintf(composition, "%s:%x\n", asset.role, digest.Sum(nil))
	}
	return fmt.Sprintf("%x", composition.Sum(nil)), nil
}
