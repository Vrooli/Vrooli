package speaker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/ingress"
	"audio-tools/internal/stt/pipeline"
)

func TestStreamingSeparationTimeoutKeepsEvidenceAndVerification(t *testing.T) {
	for _, tt := range []struct {
		name                                string
		fallback, match, unavailable, allow bool
		cause                               string
	}{
		{"filtered", false, false, false, false, "speaker_mismatch"},
		{"verified original", false, true, false, true, "separation_unavailable"},
		{"strict unavailable", false, false, true, false, "verification_unavailable"},
		{"fallback unavailable", true, false, true, true, "verification_unavailable"},
		{"fallback cannot override mismatch", true, false, false, false, "speaker_mismatch"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var extracts, verifies atomic.Int32
			var logs bytes.Buffer
			pcm := bytes.Repeat([]byte{1, 2}, 62976)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/info":
					_ = json.NewEncoder(w).Encode(pipeline.SpeakerResourceInfo{ExtractionModel: "sepformer"})
				case "/v1/extract":
					extracts.Add(1)
					_, _ = io.Copy(io.Discard, r.Body)
					select {
					case <-r.Context().Done():
					case <-time.After(3105 * time.Millisecond):
						_, _ = w.Write([]byte("late"))
					}
				case "/v1/verify":
					verifies.Add(1)
					file, _, err := r.FormFile("audio")
					if err != nil {
						t.Error(err)
						return
					}
					defer file.Close()
					wav, err := io.ReadAll(file)
					if err != nil || !bytes.Equal(wav, audioformat.WAVFromCanonicalPCM(pcm)) {
						t.Error("verification did not receive the complete original PCM")
					}
					if tt.unavailable {
						http.Error(w, "private backend profile", 503)
						return
					}
					score := 0.1
					if tt.match {
						score = .95
					}
					_ = json.NewEncoder(w).Encode(pipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "private", Threshold: .4, Matched: tt.match, Score: score, Sufficient: true, VoicedSeconds: 3.4})
				default:
					t.Error("unexpected speaker route")
				}
			}))
			defer server.Close()
			var cfg = pipeline.SpeakerConfig{Enabled: true, Mode: "filter", ExtractionEnabled: true, ProfileIDs: []string{"private"}, Threshold: .4, FallbackWithoutVerification: tt.fallback}
			iso, ext := NewStreamStages(t.Context(), cfg, &pipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()}, log.New(&logs, "", 0))
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			input := make(chan sttchain.AudioChunk, 1)
			input <- sttchain.AudioChunk{Audio: pcm}
			close(input)
			start := time.Now()
			out, stop, err := (ingress.ExtractionEnhancer{Extractor: ext}).Process(ctx, input)
			require.NoError(t, err)
			defer stop()
			var restored []byte
			for chunk := range out {
				require.True(t, chunk.ExtractionFailed)
				restored = append(restored, chunk.Audio...)
			}
			require.NoError(t, ctx.Err())
			require.Equal(t, pcm, restored)
			decision := (egress.SpeakerStage{Isolation: iso}).Apply(ctx, egress.SegmentDecision{Audio: restored, FallbackUsed: true, Text: "recognition"})
			require.Equal(t, tt.allow, decision.Outcome != egress.Reject)
			require.Equal(t, tt.cause, decision.SpeakerPolicyCause.Code())
			if tt.allow {
				require.Equal(t, "degraded", decision.SpeakerPolicy)
			} else {
				require.Equal(t, "rejected", decision.SpeakerPolicy)
			}
			require.Equal(t, int32(1), extracts.Load())
			require.Equal(t, int32(1), verifies.Load())
			require.Contains(t, logs.String(), "reason=timeout")
			require.NotContains(t, logs.String()+decision.Reason, "private")
			t.Logf("62976 samples, 3105 ms injected separator, elapsed %s", time.Since(start))
		})
	}
}

func TestSpeakerBackendFailureStaysOutOfBatchEvidence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private backend profile", 503) }))
	defer server.Close()
	for _, mode := range []string{"filter", "advisory"} {
		cfg := pipeline.SpeakerConfig{Enabled: true, Mode: mode, ExtractionEnabled: true, ProfileIDs: []string{"private"}, Threshold: .4}
		_, verdict := EvaluateBatch(t.Context(), cfg, &pipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()}, []byte{1, 2})
		require.Equal(t, mode == "advisory", verdict.Allowed)
		require.Equal(t, "verification_unavailable", verdict.PolicyCause().Code())
		require.NotEmpty(t, verdict.Reason)
		require.NotContains(t, verdict.Reason, "private")
	}
}

func TestOnlyLiveSeparationRequestsPreparation(t *testing.T) {
	requests := make(chan string, 6)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.URL.RequestURI()
		_ = json.NewEncoder(w).Encode(pipeline.SpeakerResourceInfo{Device: "cuda", ExtractionModel: "sepformer"})
	}))
	defer server.Close()
	client := &pipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client(), StartWorker: func(context.Context) error {
		t.Error("healthy metadata request started a worker")
		return nil
	}}
	ctx := t.Context()
	_, err := client.Info(ctx)
	require.NoError(t, err)
	cfg := pipeline.SpeakerConfig{Enabled: true, Mode: "filter", ProfileIDs: []string{"reader"}}
	require.Nil(t, prepareSpeaker(ctx, cfg, client, true))
	cfg.ExtractionEnabled = true
	require.NotNil(t, prepareSpeaker(ctx, cfg, client, false))
	require.NotNil(t, prepareSpeaker(ctx, cfg, client, true))
	client.StartWorker = nil
	require.NotNil(t, prepareSpeaker(ctx, cfg, client, true))
	require.Len(t, requests, 5)
	for range 3 {
		require.Equal(t, "/v1/info", <-requests)
	}
	for range 2 {
		require.Equal(t, "/v1/info?prepare_extraction=true", <-requests)
	}
}
