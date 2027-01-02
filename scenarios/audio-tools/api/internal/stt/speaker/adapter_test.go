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
	"time"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/stt/egress"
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
			_ = json.NewEncoder(w).Encode(sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "reader", Score: .75, Matched: true, Sufficient: true})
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
		extractor := prepareSpeaker(t.Context(), cfg, client, streamWindow)
		pcm := make([]byte, audioformat.CanonicalSampleRate*audioformat.CanonicalBytesPerSample)
		if !streamWindow {
			// Uploads defer the first metadata read until extraction.
			if _, err := extractor.Extract(t.Context(), pcm); err == nil || errors.Is(err, errVocalsOnlySeparator) {
				t.Fatalf("expected a transient metadata error, got %v", err)
			}
		}
		if infoCalls.Load() != 1 {
			t.Fatal("expected one failed probe before retry")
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

func TestExtractionKeepsOriginalOnlyWithStrongerSameProfileProof(t *testing.T) {
	original, separated := []byte{1, 0, 4, 0}, []byte{2, 0, 3, 0}
	for _, tc := range []struct {
		name, mode, originalProfile, separator string
		originalScore                          float64
		sufficient, matched                    bool
		keepOriginal                           bool
		verifyCalls                            int
	}{
		{"identical audio", "advisory", "reader", "speechbrain/sepformer-wsj02mix", .78, true, true, true, 1},
		{"stronger original", "advisory", "reader", "speechbrain/sepformer-wsj02mix", .78, true, true, true, 2},
		{"slight advantage", "advisory", "reader", "speechbrain/sepformer-wsj02mix", .63, true, true, false, 2},
		{"unverified original", "advisory", "reader", "speechbrain/sepformer-wsj02mix", .78, false, true, false, 2},
		{"same bytes wrong profile", "advisory", "other", "speechbrain/sepformer-wsj02mix", .78, true, true, false, 2},
		{"mismatch", "advisory", "reader", "speechbrain/sepformer-wsj02mix", .78, true, false, false, 2},
		{"untested separator", "advisory", "reader", "other-speaker-separator", .78, true, true, false, 1},
		{"unchanged filter mode", "filter", "reader", "speechbrain/sepformer-wsj02mix", .78, true, true, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := separated
			if tc.name == "identical audio" {
				candidate = original
			}
			var calls atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/extract" {
					w.Header().Set("X-Speaker-Matched", "true")
					_, _ = w.Write(candidate)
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
				proof := sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "reader", Score: .55, Sufficient: true, Matched: true}
				if bytes.Equal(audio[44:], original) {
					proof = sttpipeline.SpeakerVerifyResult{
						NClips: 1, ProfileID: tc.originalProfile, Score: tc.originalScore, Sufficient: tc.sufficient, Matched: tc.matched,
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
			cfg := sttpipeline.SpeakerConfig{
				Enabled: true, Mode: tc.mode, ExtractionEnabled: true, ProfileIDs: []string{"reader"}, Threshold: .5,
			}
			client := &sttpipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()}
			got, verdict := EvaluateBatch(t.Context(), cfg, client, original)
			want := separated
			wantScore := .55
			if tc.keepOriginal {
				wantScore = tc.originalScore
				want = original
			}
			if count := calls.Load(); verdict.Policy() != "applied" || verdict.Score != wantScore || !bytes.Equal(got, want) || count != int64(tc.verifyCalls) {
				t.Fatalf("EvaluateBatch() = %v, %+v with %d verifications, want %v with %d", got, verdict, count, want, tc.verifyCalls)
			}
			calls.Store(0)
			streamed, err := NewExtraction(t.Context(), cfg, client).Extract(t.Context(), original)
			if count := calls.Load(); err != nil || !bytes.Equal(streamed, want) || count != int64(tc.verifyCalls) {
				t.Fatalf("stream extraction = %v, %v with %d verifications, want %v with %d", streamed, err, count, want, tc.verifyCalls)
			}
		})
	}
}

func TestSharedSeparationKeepsIndependentVerification(t *testing.T) {
	t.Run("stream", func(t *testing.T) { testSharedSeparation(t, 16000, true) })
	t.Run("upload", func(t *testing.T) { testSharedSeparation(t, 48000, false) })
}

func testSharedSeparation(t *testing.T, samples int, stream bool) {
	var batches, checks atomic.Int64
	original := bytes.Repeat([]byte{9, 9}, samples)
	one, two := bytes.Repeat([]byte{1, 2}, samples), bytes.Repeat([]byte{3, 4}, samples)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/info":
			io.WriteString(w, `{"extraction_model":"sepformer","stream_extraction_batch":true,"extraction_batch_max_total_samples":1440000}`)
		case "/v1/extract-batch":
			batches.Add(1)
			if r.FormValue("profile_ids") != `["missing","one","two"]` {
				t.Error("wrong profile order")
			}
			file, _, err := r.FormFile("audio")
			if err != nil {
				t.Error(err)
				return
			}
			defer file.Close()
			wav, _ := io.ReadAll(file)
			if !bytes.Equal(wav, audioformat.WAVFromCanonicalPCM(original)) {
				t.Error("separation did not receive the entire recording")
			}
			json.NewEncoder(w).Encode(map[string]any{"results": []any{nil,
				map[string]any{"profile_id": "one", "matched": true, "audio": one},
				map[string]any{"profile_id": "two", "matched": true, "audio": two}}})
		case "/v1/verify":
			checks.Add(1)
			id := r.FormValue("profile_id")
			expected := one
			score := .1
			if id == "two" {
				expected = two
				score = .8
			}
			file, _, err := r.FormFile("audio")
			if err != nil {
				t.Error(err)
				return
			}
			defer file.Close()
			got, _ := io.ReadAll(file)
			if !bytes.Equal(got, audioformat.WAVFromCanonicalPCM(expected)) {
				t.Error("verified wrong source")
			}
			json.NewEncoder(w).Encode(sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: id, Score: score, Matched: score > .5, Sufficient: true})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	cfg := sttpipeline.SpeakerConfig{Enabled: true, Mode: "filter", ExtractionEnabled: true, Threshold: .5, ProfileIDs: []string{"missing", "one", "two"}}
	client := &sttpipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()}
	var got []byte
	if stream {
		var err error
		got, err = NewExtraction(t.Context(), cfg, client).Extract(t.Context(), original)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		var verdict egress.SpeakerVerdict
		got, verdict = EvaluateBatch(t.Context(), cfg, client, original)
		if !verdict.Matched || verdict.Policy() != "applied" || verdict.Score != .8 {
			t.Fatalf("verdict %+v", verdict)
		}
	}
	if !bytes.Equal(got, two) || batches.Load() != 1 || checks.Load() != 2 {
		t.Fatalf("selected correct source=%t shared requests=%d candidate checks=%d", bytes.Equal(got, two), batches.Load(), checks.Load())
	}
}

type coldVerifier struct{ deadline time.Time }

func (v *coldVerifier) Do(req *http.Request) (*http.Response, error) {
	v.deadline, _ = req.Context().Deadline()
	return nil, context.DeadlineExceeded
}

func TestColdStreamVerifierFinishesWithinRecoveryWindowAndHonorsPolicy(t *testing.T) {
	for _, tc := range []struct {
		fallback bool
		policy   string
	}{{false, "rejected"}, {true, "degraded"}} {
		verifier := &coldVerifier{}
		gate, _ := NewStreamStages(t.Context(), sttpipeline.SpeakerConfig{
			Enabled: true, Mode: "filter", ProfileIDs: []string{"reader"}, Threshold: .5, FallbackWithoutVerification: tc.fallback,
		}, &sttpipeline.SpeakerClient{BaseURL: "http://speaker.test", Doer: verifier}, nil)
		before := time.Now()
		verdict := gate.Evaluate(t.Context(), make([]byte, 32000))
		if !verifier.deadline.After(before) || verifier.deadline.After(time.Now().Add(3*time.Second)) {
			t.Fatalf("expected bounded final verification, got deadline %v", verifier.deadline)
		}
		if verdict.Policy() != tc.policy || verdict.Applied || verdict.Matched || verdict.Allowed != tc.fallback {
			t.Fatalf("expected %s after timeout, got %+v", tc.policy, verdict)
		}
	}
}
