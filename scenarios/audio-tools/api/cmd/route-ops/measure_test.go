package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"audio-tools/internal/catalog"
)

func TestStagedWhisperFromManifest(t *testing.T) {
	dir := t.TempDir()
	model, ok := catalog.DefaultModels().ByID("whisper-tiny")
	if !ok {
		t.Fatal("missing test model")
	}
	path := filepath.Join(dir, "ggml-tiny.bin")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	p := newHostProbe("", "")
	got, err := p.stagedArtifact(model.Artifact, dir)
	if err != nil || got.path != path {
		t.Fatalf("path %q: %v", got.path, err)
	}
	if len(got.digest) != 64 || got.verify(got.digest) != nil || got.verify(strings.Repeat("0", 64)) == nil {
		t.Fatal("expected only the declared model checksum to qualify")
	}
	if (stagedWeights{}).verify(got.digest) == nil {
		t.Fatal("accepted unpinned weights")
	}
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.stagedArtifact(model.Artifact, dir); err == nil {
		t.Fatal("accepted empty file")
	}
}

func TestOllamaRequiresObservedColdState(t *testing.T) {
	for _, tc := range []struct {
		name, after string
		want        bool
	}{
		{"unloaded", `{"models":[]}`, true},
		{"still resident", `{"models":[{"name":"test:1"}]}`, false},
		{"missing models", `{}`, false},
		{"failed probe", "failure", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var unloaded atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/ps" {
					if !unloaded.Load() {
						fmt.Fprint(w, `{"models":[{"name":"test:1"}]}`)
						return
					}
					if tc.after == "failure" {
						w.WriteHeader(503)
						fmt.Fprint(w, `{"models":[]}`)
						return
					}
					fmt.Fprint(w, tc.after)
					return
				}
				var body map[string]any
				if r.URL.Path != "/api/generate" || json.NewDecoder(r.Body).Decode(&body) != nil || body["keep_alive"] != float64(0) || body["model"] != "test:1" || body["prompt"] != nil {
					t.Errorf("bad unload: %v", body)
				}
				unloaded.Store(true)
				fmt.Fprint(w, `{"done":true,"response":""}`)
			}))
			defer srv.Close()
			err := ensureCold(srv.Client(), srv.URL, "test:1", 0)
			if (err == nil) != tc.want || !unloaded.Load() {
				t.Fatalf("err=%v unloaded=%v", err, unloaded.Load())
			}
		})
	}
}

func TestEmptySmokeCannotQualify(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"text":" ","done":true,"response":""}`)
	}))
	defer srv.Close()
	if _, _, err := postWhisperInference(srv.Client(), srv.URL, speechFixture{audio: []byte("fixture")}, time.Now()); err != errEmptyTranscript {
		t.Fatalf("blank transcript: %v", err)
	}
	if _, err := ollamaGenerate(srv.Client(), srv.URL, "test", 256); err == nil {
		t.Fatal("accepted empty generation")
	}
}

func TestWhisperExitStopsColdRetry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	bin := filepath.Join(t.TempDir(), "failed")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho failed-start >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	_, err := measureWhisper(catalog.Model{}, whisperRuntime{bin: bin}, bin, speechFixture{audio: []byte("fixture")}, defaultPlatform, "cpu")
	if err == nil || !strings.Contains(err.Error(), "failed-start") {
		t.Fatalf("lost exit: %v", err)
	}
}

func TestWhisperMeasurementDecoderOptions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, want := range map[string]string{"temperature": "0", "temperature_inc": "0", "split_on_word": "true", "response_format": "verbose_json"} {
			if got := r.PostFormValue(k); got != want {
				t.Errorf("%s = %q, want %q", k, got, want)
			}
		}
		fmt.Fprint(w, `{"text":"hello"}`)
	}))
	defer srv.Close()
	if _, _, err := postWhisperInference(srv.Client(), srv.URL, speechFixture{audio: []byte("clip")}, time.Now()); err != nil {
		t.Fatal(err)
	}
}
