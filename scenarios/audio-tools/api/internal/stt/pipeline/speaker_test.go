package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"audio-tools/internal/audioformat"
)

// fakeVerifyClient stands up a /v1/verify endpoint that reports matched =
// (score >= threshold), so EvaluateSpeaker's mode semantics can be exercised
// without real ECAPA.
func fakeVerifyClient(t *testing.T, score float64) *SpeakerClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		threshold, _ := strconv.ParseFloat(r.FormValue("threshold"), 64)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"profile_id":     r.FormValue("profile_id"),
			"matched":        score >= threshold,
			"score":          score,
			"threshold":      threshold,
			"sufficient":     true,
			"voiced_seconds": 2.0,
		})
	}))
	t.Cleanup(srv.Close)
	return &SpeakerClient{BaseURL: srv.URL, Doer: http.DefaultClient}
}

func TestEvaluateSpeakerBatchPreservesOrderedDecision(t *testing.T) {
	profileIDs := []string{"missing", "stale", "first-match", "higher-score"}
	audio := []byte{1, 0, 2, 0}
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/verify-batch" {
			t.Errorf("unexpected route %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		file, _, err := r.FormFile("audio")
		if err != nil {
			t.Errorf("audio upload: %v", err)
			return
		}
		defer file.Close()
		raw, err := io.ReadAll(file)
		if err != nil || !bytes.Equal(raw, audioformat.WAVFromCanonicalPCM(audio)) {
			t.Errorf("unexpected waveform %x, err=%v", raw, err)
		}
		var ids []string
		if err := json.Unmarshal([]byte(r.FormValue("profile_ids")), &ids); err != nil || !slices.Equal(ids, profileIDs) {
			t.Errorf("unexpected profile order %v, err=%v", ids, err)
		}
		if got := r.FormValue("threshold"); got != "0.5" {
			t.Errorf("unexpected threshold %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []*SpeakerVerifyResult{
				nil,
				nil,
				{NClips: 1, ProfileID: "first-match", Score: .6, Threshold: .5, Sufficient: true, Matched: true, VoicedSeconds: 2},
				{NClips: 1, ProfileID: "higher-score", Score: .9, Threshold: .5, Sufficient: true, Matched: true, VoicedSeconds: 2},
			},
			"errors": map[string]any{"1": map[string]any{
				"status": http.StatusConflict, "code": "speaker_model_mismatch", "error": "profile requires re-enrollment",
			}},
		})
	}))
	defer srv.Close()

	cfg := SpeakerConfig{Enabled: true, Mode: "filter", Threshold: .5, ProfileIDs: profileIDs}
	got := EvaluateSpeaker(context.Background(), cfg, &SpeakerClient{BaseURL: srv.URL, Doer: srv.Client()}, audio)
	if calls.Load() != 1 || !got.Allowed || !got.Matched || !got.Applied || got.ProfileID != profileIDs[2] || got.Score != .6 {
		t.Fatalf("expected one batch and the first configured match, calls=%d decision=%+v", calls.Load(), got)
	}
}

func TestEvaluateSpeakerBatchFallbackOnlyForUnavailableRoute(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		response string
		fallback bool
	}{
		{name: "legacy missing route", status: http.StatusNotFound, fallback: true},
		{name: "legacy rejects method", status: http.StatusMethodNotAllowed, fallback: true},
		{name: "overloaded", status: http.StatusServiceUnavailable},
		{name: "malformed success", status: http.StatusOK, response: `{"results":[null]}`},
		{name: "wrong profile result", status: http.StatusOK, response: `{"results":[{"profile_id":"two","matched":true},null]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var batches, singles atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/verify-batch":
					batches.Add(1)
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.response)
				case "/v1/verify":
					singles.Add(1)
					_ = json.NewEncoder(w).Encode(SpeakerVerifyResult{
						NClips: 1, ProfileID: r.FormValue("profile_id"), Sufficient: true, Matched: true, Score: .8, Threshold: .5,
					})
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			client := &SpeakerClient{BaseURL: srv.URL, Doer: srv.Client()}
			cfg := SpeakerConfig{Enabled: true, Mode: "filter", Threshold: .5, ProfileIDs: []string{"one", "two"}}
			for range 2 {
				got := EvaluateSpeaker(context.Background(), cfg, client, []byte{0, 0})
				if got.Allowed != tc.fallback || got.Matched != tc.fallback {
					t.Fatalf("unexpected decision: %+v", got)
				}
			}
			wantBatches, wantSingles := int64(2), int64(0)
			if tc.fallback {
				wantBatches, wantSingles = 1, 2
			}
			if batches.Load() != wantBatches || singles.Load() != wantSingles {
				t.Fatalf("batch and unary calls = %d/%d, want %d/%d", batches.Load(), singles.Load(), wantBatches, wantSingles)
			}
		})
	}
}

func TestEvaluateSpeakerBatchChecksRemainingProfilesAfterFirstGroup(t *testing.T) {
	profiles := make([]string, MaxSpeakerBatchProfiles+2)
	for i := range profiles {
		profiles[i] = fmt.Sprintf("profile-%d", i)
	}
	var batches atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		batch := batches.Add(1)
		var ids []string
		if err := json.Unmarshal([]byte(r.FormValue("profile_ids")), &ids); err != nil {
			t.Errorf("invalid profile batch: %v", err)
		}
		want := profiles[:MaxSpeakerBatchProfiles]
		if batch == 2 {
			want = profiles[MaxSpeakerBatchProfiles:]
		}
		if r.URL.Path != "/v1/verify-batch" || !slices.Equal(ids, want) {
			t.Errorf("unexpected route %q or profile group %v", r.URL.Path, ids)
		}
		results := make([]*SpeakerVerifyResult, len(ids))
		for i, id := range ids {
			results[i] = &SpeakerVerifyResult{NClips: 1, ProfileID: id, Sufficient: true, Threshold: .5, Score: .2}
			if id == profiles[len(profiles)-1] {
				results[i].Matched, results[i].Score = true, .8
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	defer srv.Close()

	cfg := SpeakerConfig{Enabled: true, Mode: "filter", Threshold: .5, ProfileIDs: profiles}
	got := EvaluateSpeaker(context.Background(), cfg, &SpeakerClient{BaseURL: srv.URL, Doer: srv.Client()}, []byte{0, 0})
	if batches.Load() != 2 || !got.Allowed || got.ProfileID != profiles[len(profiles)-1] {
		t.Fatalf("calls=%d decision=%+v", batches.Load(), got)
	}
}

// TestEvaluateSpeakerFilterMatchAndNonMatch proves the filter-mode gate: a
// matching score allows the segment; a non-matching score blocks it (the
// non-target voice is dropped).
func TestEvaluateSpeakerFilterMatchAndNonMatch(t *testing.T) {
	cfg := SpeakerConfig{Enabled: true, Mode: "filter", Threshold: 0.5, ProfileIDs: []string{"p1"}}

	match := EvaluateSpeaker(context.Background(), cfg, fakeVerifyClient(t, 0.9), []byte("pcm"))
	if !match.Allowed || !match.Matched || !match.Applied {
		t.Fatalf("matching score must allow + mark matched/applied: %+v", match)
	}

	nonMatch := EvaluateSpeaker(context.Background(), cfg, fakeVerifyClient(t, 0.1), []byte("pcm"))
	if nonMatch.Allowed {
		t.Fatalf("filter mode must block a non-matching voice: %+v", nonMatch)
	}
	if !nonMatch.Applied {
		t.Fatalf("verification ran, so Applied must be true even on non-match: %+v", nonMatch)
	}
}

// TestEvaluateSpeakerAdvisoryAllowsNonMatch proves advisory mode scores but
// never blocks: a non-matching segment is still Allowed, with Applied=true so
// consumers can see the gate ran and the score it produced.
func TestEvaluateSpeakerAdvisoryAllowsNonMatch(t *testing.T) {
	cfg := SpeakerConfig{Enabled: true, Mode: "advisory", Threshold: 0.5, ProfileIDs: []string{"p1"}}
	got := EvaluateSpeaker(context.Background(), cfg, fakeVerifyClient(t, 0.1), []byte("pcm"))
	if !got.Allowed {
		t.Fatalf("advisory mode must always allow: %+v", got)
	}
	if !got.Applied {
		t.Fatalf("advisory still RUNS verification -> Applied=true: %+v", got)
	}
	if got.Matched {
		t.Fatalf("non-matching score must not report Matched: %+v", got)
	}
}

// fakeInsufficientClient stands up a /v1/verify that reports the segment had
// too little voiced audio to judge (sufficient:false, score:0).
func fakeInsufficientClient(t *testing.T) *SpeakerClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"profile_id":     r.FormValue("profile_id"),
			"matched":        false,
			"score":          0.0,
			"sufficient":     false,
			"voiced_seconds": 0.3,
		})
	}))
	t.Cleanup(srv.Close)
	return &SpeakerClient{BaseURL: srv.URL, Doer: http.DefaultClient}
}

// TestEvaluateSpeakerInsufficientPassesThrough proves an insufficient-audio
// segment is undetermined evidence: it is never rejected (even in filter mode)
// and is flagged Applied=false / Sufficient=false so the session verifier
// ignores it during warm-up.
func TestEvaluateSpeakerInsufficientPassesThrough(t *testing.T) {
	cfg := SpeakerConfig{Enabled: true, Mode: "filter", Threshold: 0.5, ProfileIDs: []string{"p1"}}
	got := EvaluateSpeaker(context.Background(), cfg, fakeInsufficientClient(t), []byte("pcm"))
	if !got.Allowed {
		t.Fatalf("insufficient audio must never be rejected: %+v", got)
	}
	if got.Applied {
		t.Fatalf("insufficient audio is not an applied verification: %+v", got)
	}
	if got.Sufficient {
		t.Fatalf("expected Sufficient=false: %+v", got)
	}
	if got.VoicedSeconds != 0.3 {
		t.Fatalf("expected VoicedSeconds propagated: %+v", got)
	}
}

func TestEvaluateSpeakerDisabled(t *testing.T) {
	cfg := SpeakerConfig{Enabled: false}
	got := EvaluateSpeaker(context.Background(), cfg, nil, []byte("x"))
	if got.Enabled {
		t.Fatalf("expected Enabled=false")
	}
	if !got.Allowed {
		t.Fatalf("disabled should default Allowed=true")
	}
}

func TestEvaluateSpeakerOffMode(t *testing.T) {
	cfg := SpeakerConfig{Enabled: true, Mode: "off"}
	got := EvaluateSpeaker(context.Background(), cfg, nil, []byte("x"))
	if got.Enabled {
		t.Fatalf("mode=off should keep Enabled=false")
	}
}

func TestEvaluateSpeakerNoProfiles(t *testing.T) {
	cfg := SpeakerConfig{Enabled: true, Mode: "enforce", ProfileIDs: nil, FallbackWithoutVerification: true}
	got := EvaluateSpeaker(context.Background(), cfg, nil, []byte("x"))
	if !got.Allowed {
		t.Fatalf("FallbackWithoutVerification=true should allow even with no profiles")
	}
	if !strings.Contains(got.ErrorMessage, "no speaker profiles") {
		t.Fatalf("expected diagnostic, got %q", got.ErrorMessage)
	}

	cfg.FallbackWithoutVerification = false
	got = EvaluateSpeaker(context.Background(), cfg, nil, []byte("x"))
	if got.Allowed {
		t.Fatalf("FallbackWithoutVerification=false should reject")
	}
}

func TestEvaluateSpeakerNoClient(t *testing.T) {
	cfg := SpeakerConfig{Enabled: true, Mode: "enforce", ProfileIDs: []string{"p1"}, FallbackWithoutVerification: true}
	got := EvaluateSpeaker(context.Background(), cfg, nil, []byte("x"))
	if !got.Allowed {
		t.Fatalf("nil client + FallbackWithoutVerification=true should allow")
	}
}

func TestFormatSpeakerDecisionError(t *testing.T) {
	d := SpeakerDecision{ErrorMessage: "boom"}
	if got := FormatSpeakerDecisionError(d); !strings.Contains(got, "boom") {
		t.Fatalf("expected error message threaded through, got %q", got)
	}
}

func TestZeroSimilarityCountsTowardSessionRejection(t *testing.T) {
	cfg := SpeakerConfig{Enabled: true, Mode: "filter", Threshold: 0.5, ProfileIDs: []string{"p1"}, FallbackWithoutVerification: true}
	client := fakeVerifyClient(t, 0)
	state := NewSessionSpeakerState(cfg)
	for segment := 1; segment <= 2; segment++ {
		d := EvaluateSpeaker(context.Background(), cfg, client, []byte{0, 0})
		if !d.Applied || d.Allowed || d.Matched || d.ProfileID != "p1" || d.Score != 0 {
			t.Fatalf("a sufficient zero score is a verified non-match: %+v", d)
		}
		allowed := state.Observe(d).Allowed
		if allowed != (segment == 1) {
			t.Fatalf("segment %d: expected rejection after warm-up, allowed=%t", segment, allowed)
		}
	}
}

func TestExtractionBatchRejectsAmbiguousResults(t *testing.T) {
	for _, body := range []string{
		`{"results":[null]}`,
		`{"results":[{"profile_id":"b","matched":false},null]}`,
		`{"results":[{"profile_id":"a","matched":true},null]}`,
		`{"results":[{"profile_id":"a","matched":false,"audio":"AQI="},null]}`,
		`{"results":[{"profile_id":"a"},null]}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
		client := SpeakerClient{BaseURL: srv.URL, Doer: srv.Client()}
		_, err := client.ExtractProfiles(t.Context(), []byte{1, 2}, []string{"a", "b"})
		srv.Close()
		if err == nil {
			t.Errorf("accepted malformed separation %s", body)
		}
	}
}

func TestSharedSeparationUsesWorkerAndClientResponseBudgets(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		enabled                  bool
		limit, profiles, samples int
		want                     bool
	}{
		{"unadvertised", false, 0, 2, 16000, false},
		{"legacy max", true, 0, 32, 32000, true},
		{"legacy oversize", true, 0, 2, 32001, false},
		{"invalid limit", true, -1, 2, 16000, false},
		{"one enrollment", true, 1440000, 1, 16000, false},
		{"too many", true, 1440000, 33, 16000, false},
		{"four profiles fit", true, 1440000, 4, 360000, true},
		{"one sample over", true, 1440000, 4, 360001, false},
		{"more restrictive worker", true, 60000, 2, 30001, false},
		{"client response bound", true, 10000000, 2, 1000000, false},
		{"empty recording", true, 1440000, 2, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := SpeakerResourceInfo{StreamExtractionBatch: tc.enabled, ExtractionBatchMaxTotalSamples: tc.limit}
			if got := info.CanShareSeparation(tc.samples, tc.profiles); got != tc.want {
				t.Fatalf("CanShareSeparation(%d,%d) = %v, want %v", tc.samples, tc.profiles, got, tc.want)
			}
		})
	}
}
