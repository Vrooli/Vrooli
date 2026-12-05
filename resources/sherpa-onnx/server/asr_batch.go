package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const offlineSTTThreads = 4

type offlineSTT interface {
	CompositionSHA256() string
	Transcribe(context.Context, []float32) (string, error)
	Close()
}

func offlineSTTHandler(engine offlineSTT) http.Handler {
	const maxPCMBytes = 15 * streamingSampleRate * 2
	slot := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if expected := r.Header.Get("X-Sherpa-Composition-SHA256"); expected != "" && expected != engine.CompositionSHA256() {
			http.Error(w, "offline recognizer composition mismatch", http.StatusPreconditionFailed)
			return
		}
		if r.Header.Get("Content-Type") != "application/octet-stream" {
			http.Error(w, "expected 16 kHz mono PCM16LE as application/octet-stream", http.StatusUnsupportedMediaType)
			return
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			http.Error(w, "offline recognizer is busy", http.StatusServiceUnavailable)
			return
		}
		controller := http.NewResponseController(w)
		if err := controller.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			http.Error(w, "could not bound PCM read", http.StatusInternalServerError)
			return
		}
		pcm, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPCMBytes))
		_ = controller.SetReadDeadline(time.Time{})
		if err != nil {
			if os.IsTimeout(err) {
				http.Error(w, "PCM upload timed out", http.StatusRequestTimeout)
				return
			}
			if _, exceeded := err.(*http.MaxBytesError); exceeded {
				http.Error(w, "audio exceeds 15 seconds", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "could not read PCM", http.StatusBadRequest)
			return
		}
		if len(pcm) == 0 || len(pcm)%2 != 0 {
			http.Error(w, "expected complete PCM16LE samples", http.StatusBadRequest)
			return
		}
		text, err := engine.Transcribe(r.Context(), decodePCM16LE(nil, pcm))
		if err != nil {
			http.Error(w, "offline transcription failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Text              string `json:"text"`
			CompositionSHA256 string `json:"composition_sha256"`
		}{Text: text, CompositionSHA256: engine.CompositionSHA256()})
	})
}

// offlineComposition binds the profile and selected graph bytes without
// depending on the host's extraction path.
func offlineComposition(dir, kind string, featureDim int, files []string) (string, error) {
	composition := sha256.New()
	fmt.Fprintf(composition, "sherpa-offline-v2\nkind:%s\nrate:%d\nfeatures:%d\nthreads:%d\nprovider:cpu\ndecoding:greedy_search\n",
		kind, streamingSampleRate, featureDim, offlineSTTThreads)
	for _, name := range files {
		file, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return "", fmt.Errorf("fingerprint offline %s: %w", name, err)
		}
		digest := sha256.New()
		_, err = io.Copy(digest, file)
		closeErr := file.Close()
		if err != nil {
			return "", fmt.Errorf("fingerprint offline %s: %w", name, err)
		}
		if closeErr != nil {
			return "", fmt.Errorf("close offline %s: %w", name, closeErr)
		}
		fmt.Fprintf(composition, "%s:%x\n", name, digest.Sum(nil))
	}
	return fmt.Sprintf("%x", composition.Sum(nil)), nil
}

func offlineSTTHealthHandler(engine offlineSTT) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			CompositionSHA256 string `json:"composition_sha256"`
		}{CompositionSHA256: engine.CompositionSHA256()})
	}
}
