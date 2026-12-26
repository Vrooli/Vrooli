package speaker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"audio-tools/internal/audioformat"
	sttpipeline "audio-tools/internal/stt/pipeline"
)

func TestDisabledConfigurationsDoNotConstructSpeakerStages(t *testing.T) {
	if got, _ := NewStreamStages(t.Context(), sttpipeline.SpeakerConfig{}, nil, nil); got != nil {
		t.Fatalf("NewStreamStages() = %T; want nil for disabled config", got)
	}
	if got := NewExtraction(t.Context(), sttpipeline.SpeakerConfig{Enabled: true, ExtractionEnabled: true, ProfileIDs: []string{"profile-a"}}, nil); got != nil {
		t.Fatalf("NewExtraction() = %T; want nil without a speaker client", got)
	}
}

func TestStreamExtractionSkipsWindowsThatCannotMeetVerificationFloor(t *testing.T) {
	var infoCalls, extractCalls, verifyCalls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/info":
			infoCalls.Add(1)
			_ = json.NewEncoder(w).Encode(sttpipeline.SpeakerResourceInfo{
				ExtractionModel: "speechbrain/sepformer-wsj02mix", MinVerifyVoicedSeconds: 1,
			})
		case "/v1/extract":
			extractCalls.Add(1)
			w.Header().Set("X-Speaker-Matched", "true")
			_, _ = w.Write(make([]byte, audioformat.CanonicalSampleRate*audioformat.CanonicalBytesPerSample))
		case "/v1/verify":
			verifyCalls.Add(1)
			_ = json.NewEncoder(w).Encode(sttpipeline.SpeakerVerifyResult{ProfileID: "reader", Score: .75, Matched: true, Sufficient: true})
		}
	}))
	defer server.Close()
	extract := NewExtraction(t.Context(), sttpipeline.SpeakerConfig{
		Enabled: true, Mode: "filter", ExtractionEnabled: true, ProfileIDs: []string{"reader"}, Threshold: .5, FallbackWithoutVerification: true,
	}, &sttpipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()})
	if extract == nil || infoCalls.Load() != 1 {
		t.Fatal("healthy optional extraction should probe and reuse metadata")
	}
	ctx := context.Background()
	second := audioformat.CanonicalSampleRate * audioformat.CanonicalBytesPerSample
	for _, size := range []int{second / 2, second * 4 / 5, second - audioformat.CanonicalBytesPerSample} {
		if _, err := extract.Extract(ctx, make([]byte, size)); err != errWindowTooShort {
			t.Fatalf("Extract(%d bytes) = %v, want %v", size, err, errWindowTooShort)
		}
	}
	if infoCalls.Load() != 1 || extractCalls.Load() != 0 || verifyCalls.Load() != 0 {
		t.Fatalf("short windows made %d info, %d separator and %d candidate verifier calls", infoCalls.Load(), extractCalls.Load(), verifyCalls.Load())
	}
	// At the exact resource floor, processing can still succeed and must
	// traverse the existing extraction and candidate verification gates.
	if _, err := extract.Extract(ctx, make([]byte, second)); err != nil {
		t.Fatalf("Extract(exact floor) = %v", err)
	}
	if infoCalls.Load() != 1 || extractCalls.Load() != 1 || verifyCalls.Load() != 1 {
		t.Fatalf("exact-floor window made %d info, %d separator and %d candidate verifier calls", infoCalls.Load(), extractCalls.Load(), verifyCalls.Load())
	}
}

func TestExtractionRefusesVocalsSeparatorAndRetriesUnavailableMetadata(t *testing.T) {
	for _, streamWindow := range []bool{false, true} {
		var infoCalls, audioCalls atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/info" {
				audioCalls.Add(1)
				http.Error(w, "unexpected audio request", http.StatusBadRequest)
				return
			}
			if infoCalls.Add(1) == 1 {
				http.Error(w, "warming up", http.StatusServiceUnavailable)
				return
			}
			_ = json.NewEncoder(w).Encode(sttpipeline.SpeakerResourceInfo{
				Backend: "sherpa-onnx", ExtractionModel: "spleeter-2stems-fp16", MinVerifyVoicedSeconds: 1,
			})
		}))
		defer server.Close()

		client := &sttpipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()}
		cfg := sttpipeline.SpeakerConfig{Enabled: true, Mode: "filter", ExtractionEnabled: true, ProfileIDs: []string{"reader"}}
		extractor := newExtraction(cfg, client, false, streamWindow)
		pcm := make([]byte, audioformat.CanonicalSampleRate*audioformat.CanonicalBytesPerSample)
		if _, err := extractor.Extract(context.Background(), pcm); err == nil || errors.Is(err, errVocalsOnlySeparator) {
			t.Fatalf("expected a transient metadata error, got %v", err)
		}
		for range 2 {
			if _, err := extractor.Extract(context.Background(), pcm); !errors.Is(err, errVocalsOnlySeparator) {
				t.Fatalf("expected refusal for vocals/accompaniment, got %v", err)
			}
		}
		if infoCalls.Load() != 2 || audioCalls.Load() != 0 {
			t.Fatalf("stream=%t: metadata calls=%d, audio calls=%d", streamWindow, infoCalls.Load(), audioCalls.Load())
		}
	}
}

func TestBatchExtractionKeepsOriginalOnlyWithStrongerSameProfileProof(t *testing.T) {
	original, separated := []byte{1, 0, 4, 0}, []byte{2, 0, 3, 0}
	for _, tc := range []struct {
		name, mode, originalProfile, separator string
		originalScore                          float64
		sufficient, matched                    bool
		keepOriginal                           bool
		verifyCalls                            int
	}{
		{"stronger original", "advisory", "reader", "speechbrain/sepformer-wsj02mix", .78, true, true, true, 2},
		{"slight advantage", "advisory", "reader", "speechbrain/sepformer-wsj02mix", .63, true, true, false, 2},
		{"unverified original", "advisory", "reader", "speechbrain/sepformer-wsj02mix", .78, false, true, false, 2},
		{"same bytes wrong profile", "advisory", "other", "speechbrain/sepformer-wsj02mix", .78, true, true, false, 2},
		{"mismatch", "advisory", "reader", "speechbrain/sepformer-wsj02mix", .78, true, false, false, 2},
		{"untested separator", "advisory", "reader", "other-speaker-separator", .78, true, true, false, 1},
		{"unchanged filter mode", "filter", "reader", "speechbrain/sepformer-wsj02mix", .78, true, true, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/extract" {
					w.Header().Set("X-Speaker-Matched", "true")
					_, _ = w.Write(separated)
					return
				}
				if r.URL.Path == "/v1/info" {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(sttpipeline.SpeakerResourceInfo{Backend: "speechbrain", ExtractionModel: tc.separator})
					return
				}
				calls.Add(1)
				f, _, err := r.FormFile("audio")
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				defer f.Close()
				audio, err := io.ReadAll(f)
				if err != nil || len(audio) < 44 {
					http.Error(w, "missing audio", http.StatusBadRequest)
					return
				}
				proof := sttpipeline.SpeakerVerifyResult{ProfileID: "reader", Score: .55, Sufficient: true, Matched: true}
				if bytes.Equal(audio[44:], original) {
					proof = sttpipeline.SpeakerVerifyResult{
						ProfileID: tc.originalProfile, Score: tc.originalScore, Sufficient: tc.sufficient, Matched: tc.matched,
					}
				} else if !bytes.Equal(audio[44:], separated) {
					http.Error(w, "unexpected audio", http.StatusBadRequest)
					return
				}
				proof.Backend, proof.Model, proof.VadModel = "speechbrain", "speechbrain/spkrec-ecapa-voxceleb", "silero"
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(proof)
			}))
			defer server.Close()
			extract := NewBatchExtraction(sttpipeline.SpeakerConfig{
				Enabled: true, Mode: tc.mode, ExtractionEnabled: true, ProfileIDs: []string{"reader"}, Threshold: .5,
			}, &sttpipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()})
			got, err := extract.Extract(context.Background(), original)
			want := separated
			if tc.keepOriginal {
				want = original
			}
			if count := calls.Load(); err != nil || !bytes.Equal(got, want) || count != int64(tc.verifyCalls) {
				t.Fatalf("Extract() = %v, %v with %d verifications, want %v with %d", got, err, count, want, tc.verifyCalls)
			}
		})
	}
}
