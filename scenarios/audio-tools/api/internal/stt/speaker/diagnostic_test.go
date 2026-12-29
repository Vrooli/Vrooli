package speaker

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"audio-tools/internal/stt/pipeline"
)

func TestUnavailableSpeakerDiagnosticDoesNotExposeEnrollment(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		var buf bytes.Buffer
		cfg := pipeline.SpeakerConfig{Enabled: true, Mode: "filter", Threshold: .4, ProfileIDs: []string{"private-name"}, FallbackWithoutVerification: fallback}
		verifier, _ := NewStreamStages(t.Context(), cfg, nil, log.New(&buf, "", 0))
		v := verifier.Evaluate(t.Context(), []byte{0, 0})
		if v.Allowed != fallback || v.Matched || v.Applied {
			t.Fatalf("unexpected verdict: %+v", v)
		}
		entry := buf.String()
		if !strings.Contains(entry, "phase=unavailable matched=false") || strings.Contains(entry, "private-name") || strings.Contains(entry, "not configured") {
			t.Fatalf("unexpected diagnostic %q", entry)
		}
	}
}

func TestInsufficientVoiceDiagnosticPreservesSubsecondDuration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"profile_id":"reader","score":0,"sufficient":false,"voiced_seconds":0.996}`))
	}))
	defer server.Close()
	var buf bytes.Buffer
	cfg := pipeline.SpeakerConfig{Enabled: true, Mode: "filter", Threshold: .4, ProfileIDs: []string{"reader"}, FallbackWithoutVerification: true}
	gate, _ := NewStreamStages(t.Context(), cfg, &pipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()}, log.New(&buf, "", 0))
	if verdict := gate.Evaluate(t.Context(), make([]byte, 32000)); verdict.Policy() != "degraded" || !strings.Contains(buf.String(), "sufficient=false voiced=0.996s ") {
		t.Fatalf("expected an unverified draft with the measured duration, got %v and %q", verdict, buf.String())
	}
}

func TestExtractionFallbackDiagnosticsSeparateShortAudioFromMissingProof(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/info" {
			w.Write([]byte(`{"extraction_model":"sepformer","min_verify_voiced_seconds":1}`))
			return
		}
		http.Error(w, "private-backend-message", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	var buf bytes.Buffer
	cfg := pipeline.SpeakerConfig{Enabled: true, ExtractionEnabled: true, Mode: "filter", Threshold: .4, ProfileIDs: []string{"private-profile"}}
	_, extract := NewStreamStages(t.Context(), cfg, &pipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()}, log.New(&buf, "", 0))
	for _, tc := range []struct {
		bytes int
		want  string
	}{{16000, "reason=short_window samples=8000 "}, {48000, "reason=unavailable samples=24000 "}} {
		buf.Reset()
		if _, err := extract.Extract(t.Context(), make([]byte, tc.bytes)); err == nil {
			t.Fatal("unexpected extraction success")
		}
		if !strings.Contains(buf.String(), tc.want) || strings.Contains(buf.String(), "private") {
			t.Fatalf("unexpected extraction diagnostic %q", buf.String())
		}
	}
}

func TestExtractionLogsFurthestVerificationStage(t *testing.T) {
	for _, tc := range []struct {
		match, sufficient bool
		reason            string
	}{{false, false, "no_match"}, {true, false, "insufficient_voice"}, {true, true, "below_threshold"}} {
		t.Run(tc.reason, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/info":
					w.Write([]byte(`{"extraction_model":"sepformer"}`))
				case "/v1/extract":
					if tc.match {
						w.Header().Set("X-Speaker-Matched", "true")
					}
					w.Write([]byte{1, 2})
				case "/v1/verify":
					if tc.sufficient {
						w.Write([]byte(`{"profile_id":"reader","sufficient":true,"score":0.15}`))
					} else {
						w.Write([]byte(`{"profile_id":"reader","score":0,"sufficient":false,"score":0}`))
					}
				default:
					t.Errorf("unexpected request to %s", r.URL.Path)
				}
			}))
			defer server.Close()
			var buf bytes.Buffer
			cfg := pipeline.SpeakerConfig{Enabled: true, ExtractionEnabled: true, Mode: "filter", Threshold: .4, ProfileIDs: []string{"reader"}}
			_, extract := NewStreamStages(t.Context(), cfg, &pipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()}, log.New(&buf, "", 0))
			if _, err := extract.Extract(t.Context(), []byte{1, 2}); err == nil || !strings.Contains(buf.String(), "reason="+tc.reason+" ") {
				t.Fatalf("unexpected diagnostic %q and error %v", buf.String(), err)
			}
		})
	}
}
