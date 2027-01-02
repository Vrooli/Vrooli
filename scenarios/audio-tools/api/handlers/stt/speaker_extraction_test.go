package stt

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/stt/ingress"
	sttpipeline "audio-tools/internal/stt/pipeline"
	sttspeaker "audio-tools/internal/stt/speaker"
)

type extractionUploads struct {
	verifyCalls        int
	input, candidate   []byte
	profile, threshold string
}

// fakeExtractResource records the original upload and the verification request
// so assertions can bind the proof to the exact separated audio.
func fakeExtractResource(t *testing.T, cleaned []byte, matched bool, proof sttpipeline.SpeakerVerifyResult, minVerifySeconds ...float64) (*sttpipeline.SpeakerClient, *extractionUploads) {
	t.Helper()
	got := &extractionUploads{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/info" {
			info := sttpipeline.SpeakerResourceInfo{
				Backend: "speechbrain", ExtractionModel: "speechbrain/sepformer-wsj02mix",
			}
			if len(minVerifySeconds) > 0 {
				info.MinVerifyVoicedSeconds = minVerifySeconds[0]
			}
			_ = json.NewEncoder(w).Encode(info)
			return
		}
		f, _, err := r.FormFile("audio")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer f.Close()
		upload, err := io.ReadAll(f)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/v1/extract":
			got.input = upload
			w.Header().Set("X-Speaker-Score", "0.91")
			if matched {
				w.Header().Set("X-Speaker-Matched", "true")
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(cleaned)
		case "/v1/verify":
			got.verifyCalls++
			got.candidate, got.profile, got.threshold = upload, r.FormValue("profile_id"), r.FormValue("threshold")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(proof)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return &sttpipeline.SpeakerClient{BaseURL: srv.URL, Doer: http.DefaultClient}, got
}

func TestShortUploadSkipsSeparationButStillVerifiesOriginal(t *testing.T) {
	cfg := sttpipeline.SpeakerConfig{Enabled: true, Mode: "filter", ExtractionEnabled: true, ProfileIDs: []string{"reader"}, Threshold: .4}
	const rate = audioformat.CanonicalSampleRate
	pcm := make([]byte, (rate-1)*audioformat.CanonicalBytesPerSample)
	for _, fallback := range []bool{false, true} {
		cfg.FallbackWithoutVerification = fallback
		proof := sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "reader", Sufficient: false, VoicedSeconds: .996}
		client, uploads := fakeExtractResource(t, pcm, true, proof, 1)
		selected, verdict := sttspeaker.EvaluateBatch(t.Context(), cfg, client, pcm)
		require.Zero(t, len(uploads.input), "an impossible separation must not run")
		require.Equal(t, 1, uploads.verifyCalls)
		require.Equal(t, audioformat.WAVFromCanonicalPCM(pcm), uploads.candidate)
		require.Equal(t, pcm, selected)
		require.Equal(t, fallback, verdict.Allowed)
		require.Equal(t, fallback, verdict.FallbackUsed)
		require.False(t, verdict.Matched)
	}

	exact := make([]byte, rate*audioformat.CanonicalBytesPerSample)
	proof := sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "reader", Sufficient: true, Matched: true, Score: .86}
	client, uploads := fakeExtractResource(t, exact, true, proof, 1)
	_, verdict := sttspeaker.EvaluateBatch(t.Context(), cfg, client, exact)
	require.NotEmpty(t, uploads.input)
	require.Equal(t, 1, uploads.verifyCalls)
	require.Equal(t, "applied", verdict.Policy())
}

func TestSpeakerExtractionDefaultWindowMeetsResourceMinimum(t *testing.T) {
	proof := sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "p1", Sufficient: true, Matched: true, Score: .88}
	cleaned := make([]byte, ingress.DefaultExtractionWindowBytes)
	client, uploads := fakeExtractResource(t, cleaned, true, proof, 1.0)
	ext := sttspeaker.NewExtraction(t.Context(), sttpipeline.SpeakerConfig{
		Enabled: true, ExtractionEnabled: true, ProfileIDs: []string{"p1"}, Threshold: .35, Mode: "filter",
	}, client)

	// The old 800 ms steady-state window was refused by the adapter before it
	// reached the separator. The default window must be long enough to run.
	_, err := ext.Extract(context.Background(), make([]byte, 16000*2*800/1000))
	require.ErrorContains(t, err, "minimum voiced duration")
	require.Empty(t, uploads.input)

	out, err := ext.Extract(context.Background(), make([]byte, ingress.DefaultExtractionWindowBytes))
	require.NoError(t, err)
	require.Equal(t, cleaned, out)
	require.NotEmpty(t, uploads.input)
}

// TestCurrentSpeakerExtraction_NilUnlessEnabled proves the ingress extractor is
// omitted unless extraction is explicitly enabled with a bound profile.
func TestCurrentSpeakerExtraction_NilUnlessEnabled(t *testing.T) {
	extractor := func(client *sttpipeline.SpeakerClient) ingress.TargetExtractor {
		load := currentSpeakerStages(Deps{SpeakerResource: client}, false)
		if load == nil {
			return nil
		}
		_, ext := load(t.Context())
		return ext
	}
	resetSpeakerCfg()
	t.Cleanup(resetSpeakerCfg)

	client, _ := fakeExtractResource(t, []byte("x"), true, sttpipeline.SpeakerVerifyResult{})

	// Default config (disabled) -> nil.
	require.Nil(t, extractor(client))

	// Enabled + mode set but extraction OFF -> still nil.
	speakerCfgMu.Lock()
	speakerCfg = speakerCfgDoc{Enabled: true, Mode: "filter", ProfileIDs: []string{"p1"}}
	speakerCfgMu.Unlock()
	require.Nil(t, extractor(client))

	// Extraction enabled but no profile -> nil.
	speakerCfgMu.Lock()
	speakerCfg = speakerCfgDoc{Enabled: true, Mode: "filter", ExtractionEnabled: true}
	speakerCfgMu.Unlock()
	require.Nil(t, extractor(client))

	// All conditions met -> built.
	speakerCfgMu.Lock()
	speakerCfg = speakerCfgDoc{Enabled: true, Mode: "filter", ExtractionEnabled: true, ProfileIDs: []string{"p1"}}
	speakerCfgMu.Unlock()
	require.NotNil(t, extractor(client))

	// No resource client -> nil even when fully configured.
	require.Nil(t, extractor(nil))
}

// TestSpeakerExtraction_ReturnsCleanedOnMatch proves the adapter WAV-wraps the
// PCM window for the resource and returns the cleaned canonical PCM on a match.
func TestSpeakerExtraction_ReturnsCleanedOnMatch(t *testing.T) {
	cleaned := []byte{9, 9, 9, 9}
	client, uploads := fakeExtractResource(t, cleaned, true, sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "p1", Sufficient: true, Matched: true, Score: 0.88})
	ext := sttspeaker.NewExtraction(t.Context(), sttpipeline.SpeakerConfig{Enabled: true, ExtractionEnabled: true, ProfileIDs: []string{"p1"}, Threshold: 0.35, Mode: "filter"}, client)
	out, err := ext.Extract(context.Background(), []byte{1, 2, 3, 4})
	require.NoError(t, err)
	require.Equal(t, cleaned, out, "matched profile returns the resource's cleaned audio")

	// The resource received WAV-wrapped audio, not the raw PCM window.
	require.Equal(t, audioformat.WAVFromCanonicalPCM([]byte{1, 2, 3, 4}), uploads.input)
	require.Equal(t, audioformat.WAVFromCanonicalPCM(cleaned), uploads.candidate)
	require.Equal(t, "p1", uploads.profile)
	require.Equal(t, "0.35", uploads.threshold)
}

// A high numerical score cannot override the resource's no-match verdict, and
// a malformed response cannot shorten the recognizer's timeline.
func TestSpeakerExtraction_RejectsUnmatchedAndTruncatedAudio(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cleaned []byte
		matched bool
		reason  string
	}{
		{name: "no match", cleaned: []byte{9, 9, 9, 9}, reason: "no enrolled speaker matched"},
		{name: "truncated", cleaned: []byte{9, 9}, matched: true, reason: "2 PCM bytes for a 4-byte window"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, uploads := fakeExtractResource(t, tc.cleaned, tc.matched, sttpipeline.SpeakerVerifyResult{})
			ext := sttspeaker.NewExtraction(t.Context(), sttpipeline.SpeakerConfig{Enabled: true, ExtractionEnabled: true, ProfileIDs: []string{"p1"}, Mode: "filter"}, client)
			out, err := ext.Extract(t.Context(), []byte{1, 2, 3, 4})
			require.ErrorContains(t, err, tc.reason)
			require.Nil(t, out)
			require.Empty(t, uploads.candidate)
		})
	}
}

func TestSpeakerExtraction_RequiresSufficientIdentityProof(t *testing.T) {
	for _, tc := range []struct {
		name  string
		proof sttpipeline.SpeakerVerifyResult
	}{
		{name: "candidate rejected", proof: sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "p1", Sufficient: true, Score: .42}},
		{name: "insufficient speech", proof: sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "p1", Matched: true, Score: .9}},
		{name: "verdict below policy threshold", proof: sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "p1", Sufficient: true, Matched: true, Score: .42}},
		{name: "missing profile", proof: sttpipeline.SpeakerVerifyResult{Sufficient: true, Matched: true, Score: .9}},
		{name: "different profile", proof: sttpipeline.SpeakerVerifyResult{NClips: 1, ProfileID: "p2", Sufficient: true, Matched: true, Score: .9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := fakeExtractResource(t, []byte{9, 9, 9, 9}, true, tc.proof)
			ext := sttspeaker.NewExtraction(t.Context(), sttpipeline.SpeakerConfig{Enabled: true, ExtractionEnabled: true, ProfileIDs: []string{"p1"}, Threshold: .5, Mode: "advisory"}, client)
			out, err := ext.Extract(t.Context(), []byte{1, 2, 3, 4})
			require.ErrorContains(t, err, "no enrolled speaker matched")
			require.Nil(t, out)
		})
	}
}

// TestSpeakerExtraction_PassthroughWhenNothingToDo covers disabled extraction.
func TestSpeakerExtraction_PassthroughWhenNothingToDo(t *testing.T) {
	require.Nil(t, sttspeaker.NewExtraction(t.Context(), sttpipeline.SpeakerConfig{}, nil))
}

func TestUnavailableExtractionDoesNotBufferOptionalStream(t *testing.T) {
	resetSpeakerCfg()
	t.Cleanup(resetSpeakerCfg)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "offline", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	deps := Deps{SpeakerResource: &sttpipeline.SpeakerClient{BaseURL: server.URL, Doer: server.Client()}}
	for _, fallback := range []bool{true, false} {
		speakerCfgMu.Lock()
		speakerCfg = speakerCfgDoc{Enabled: true, Mode: "filter", ExtractionEnabled: true, ProfileIDs: []string{"reader"}, FallbackWithoutVerification: fallback}
		speakerCfgMu.Unlock()
		isolation, ext := currentSpeakerStages(deps, false)(t.Context())
		require.NotNil(t, isolation)
		if fallback {
			require.Nil(t, ext, "unavailable optional separation must not buffer 1.5 s of speech")
		} else {
			require.NotNil(t, ext, "keep the strict path")
		}
	}
}

func TestMissingSeparationCannotBeClearedByVoiceMatch(t *testing.T) {
	resetSpeakerCfg()
	t.Cleanup(resetSpeakerCfg)
	// This resource verifies the profile but has no separation metadata.
	deps := Deps{SpeakerResource: fakeSpeakerResource(t)}
	for _, requested := range []bool{false, true} {
		cfg := pastWarmupCfg("reader")
		cfg.ExtractionEnabled = requested
		cfg.FallbackWithoutVerification = true
		setBatchSpeakerConfig(t, cfg)
		iso, extractor := currentSpeakerStages(deps, false)(t.Context())
		require.Nil(t, extractor)
		verdict := iso.Evaluate(t.Context(), make([]byte, 64000))
		require.True(t, verdict.Matched && verdict.Allowed)
		require.Equal(t, requested, verdict.FallbackUsed)
	}
}
