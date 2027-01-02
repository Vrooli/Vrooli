package sttchain

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"

	"audio-tools/internal/audioformat"
)

func TestSherpaBatchRequiresMatchedComposition(t *testing.T) {
	respond := func(composition string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				pcm, err := io.ReadAll(r.Body)
				if err != nil || !bytes.Equal(pcm, []byte{1, 2}) ||
					r.URL.Path != "/v1/audio/transcriptions" ||
					r.Header.Get("X-Sherpa-Composition-SHA256") != "expected" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			} else if r.URL.Path != "/healthz/offline-stt" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, `{"text":"fixture","composition_sha256":"`+composition+`"}`)
		}))
	}
	good, wrong := respond("expected"), respond("other")
	defer good.Close()
	defer wrong.Close()

	backend := &SherpaBatchBackend{Endpoint: good.URL, ModelID: "fixture-model", Composition: "expected"}
	req := Request{Audio: audioformat.WAVFromCanonicalPCM([]byte{1, 2}), Format: "wav", Model: "fixture-model"}
	result, err := backend.Transcribe(t.Context(), req)
	if err != nil || result.Text != "fixture" || result.ModelID != "fixture-model" || !backend.IsServiceable(t.Context()) {
		t.Fatalf("matching composition: result=%+v err=%v", result, err)
	}
	backend.Endpoint = wrong.URL
	if _, err := backend.Transcribe(t.Context(), req); !errors.Is(err, ErrUnaryModelUnavailable) || backend.IsServiceable(t.Context()) {
		t.Fatalf("mismatched composition: %v", err)
	}
}

func TestSherpaBatchNormalizesAndBoundsNoncanonicalWAV(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required to resample WAV")
	}
	const rate = 8000
	short := audioformat.WAVFromPCM16Mono(make([]byte, rate*2), rate)
	pcm, err := sherpaBatchPCM(t.Context(), audioformat.CodecWAV, short)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(pcm)
	if err != nil || len(got) != audioformat.CanonicalSampleRate*2 {
		t.Fatalf("normalized %d bytes: %v", len(got), err)
	}
	long := audioformat.WAVFromPCM16Mono(make([]byte, 16*rate*2), rate)
	if _, err := sherpaBatchPCM(t.Context(), audioformat.CodecWAV, long); !errors.Is(err, audioformat.ErrPCMOutputLimit) {
		t.Fatalf("oversized decoded WAV: %v", err)
	}
}

func TestSherpaBatchRuntimeLossAfterReadiness(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusPreconditionFailed, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					_, _ = io.WriteString(w, `{"composition_sha256":"expected"}`)
					return
				}
				w.WriteHeader(status)
			}))
			defer server.Close()
			backend := &SherpaBatchBackend{Endpoint: server.URL, ModelID: "fixture", Composition: "expected"}
			chain := NewChain(Options{
				EnableLocal: true,
				BatchModels: map[string]Provider{"fixture": NewBatchProvider("sherpa-stt", backend, nil)},
			})
			_, err := chain.Execute(t.Context(), Request{Audio: []byte{1, 2}, Format: "pcm_s16le", Model: "fixture"})
			if !errors.Is(err, ErrUnaryModelUnavailable) {
				t.Fatalf("got %v, want unavailable for HTTP %d", err, status)
			}
		})
	}
}

func TestSherpaBatchCanonicalInputsUseTheSameSizeError(t *testing.T) {
	pcm := make([]byte, 15*audioformat.CanonicalSampleRate*audioformat.CanonicalBytesPerSample+2)
	for _, input := range []struct {
		codec audioformat.Codec
		data  []byte
	}{
		{audioformat.CodecPCMS16LE, pcm},
		{audioformat.CodecWAV, audioformat.WAVFromCanonicalPCM(pcm)},
	} {
		if _, err := sherpaBatchPCM(t.Context(), input.codec, input.data); !errors.Is(err, audioformat.ErrPCMOutputLimit) {
			t.Fatalf("%s: got %v, want decoded size error", input.codec, err)
		}
	}
}
