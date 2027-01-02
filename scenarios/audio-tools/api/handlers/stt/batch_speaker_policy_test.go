package stt

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/pipeline"
	audiomocks "audio-tools/testsupport/audio/mocks"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func TestBatchSpeakerPolicyRefusesExpandedAudioBeforeRecognition(t *testing.T) {
	cfg := pastWarmupCfg("profile-1")
	cfg.Mode, cfg.FallbackWithoutVerification = "advisory", true
	setBatchSpeakerConfig(t, cfg)
	runner := audiomocks.NewFakeRunner(make([]byte, pipeline.MaxAudioSize+2), nil)
	engine := audioformat.New(audioformat.WithRunner(runner), audioformat.WithFfmpegProbe(func() bool { return true }))
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, BatchModels: map[string]sttchain.Provider{"whisper-small": provider}})
	client := newSTTRuntimeClient(t, Deps{Chain: chain, Engine: engine})
	request := connect.NewRequest(&sttv1.TranscribeRequest{
		Audio: []byte{0x1a, 0x45, 0xdf, 0xa3}, Format: commonv1.AudioFormat_AUDIO_FORMAT_WEBM,
	})
	request.Header().Set("X-Audio-Model-ID", "whisper-small")
	_, err := client.Transcribe(context.Background(), request)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Zero(t, provider.CallCount())
}

func TestApplyBatchSpeakerPolicyReportsAppliedVerification(t *testing.T) {
	setBatchSpeakerConfig(t, pastWarmupCfg("profile-1"))
	h := &connectHandler{deps: Deps{SpeakerResource: fakeSpeakerResourceWithScore(t, 0.9)}}
	pcm := make([]byte, 32_000)
	got, outcome, err := h.applyBatchSpeakerPolicy(context.Background(), pcm, audioformat.CodecPCMS16LE)
	require.NoError(t, err)
	require.Equal(t, pcm, got)
	require.NotNil(t, outcome)
	require.True(t, outcome.Allowed)
	require.True(t, outcome.Applied)
	require.False(t, outcome.FallbackUsed)
	require.InDelta(t, 0.9, outcome.Score, 1e-6)
	response := &sttv1.TranscribeResponse{}
	h.addBatchSpeakerPolicy(response, outcome)
	require.NotContains(t, response.GetPolicyDetails(), "speaker_policy_cause")
	require.NotContains(t, response.GetPolicyDetails(), "speaker_extraction_disposition")
}

func TestApplyBatchSpeakerPolicyReportsOriginalAndWithheldMix(t *testing.T) {
	for _, tt := range []struct {
		mode, disposition string
	}{
		{mode: "advisory", disposition: "original"},
		{mode: "filter", disposition: "rejected"},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			cfg := pastWarmupCfg("profile-1")
			cfg.Mode = tt.mode
			cfg.ExtractionEnabled = true
			setBatchSpeakerConfig(t, cfg)
			h := &connectHandler{deps: Deps{SpeakerResource: fakeSpeakerResourceWithScore(t, 0.1)}}
			pcm := make([]byte, 32_000)
			got, outcome, err := h.applyBatchSpeakerPolicy(context.Background(), pcm, audioformat.CodecPCMS16LE)
			require.NoError(t, err)
			require.Equal(t, pcm, got)
			response := &sttv1.TranscribeResponse{}
			h.addBatchSpeakerPolicy(response, outcome)
			require.Equal(t, tt.disposition, response.GetPolicyDetails()["speaker_extraction_disposition"])
		})
	}
}

func TestApplyBatchSpeakerPolicyReportsSeparatedInput(t *testing.T) {
	cfg := pastWarmupCfg("profile-1")
	cfg.ExtractionEnabled = true
	setBatchSpeakerConfig(t, cfg)
	pcm := make([]byte, 32_000)
	separated := make([]byte, len(pcm))
	separated[1] = 1
	client, uploads := fakeExtractResource(t, separated, true, pipeline.SpeakerVerifyResult{
		NClips: 1, ProfileID: "profile-1", Sufficient: true, Matched: true, Score: 0.9,
	})
	h := &connectHandler{deps: Deps{SpeakerResource: client}}
	got, outcome, err := h.applyBatchSpeakerPolicy(context.Background(), pcm, audioformat.CodecPCMS16LE)
	require.NoError(t, err)
	require.Equal(t, separated, got)
	require.Equal(t, 1, uploads.verifyCalls)
	require.Equal(t, 0.9, outcome.Score)
	require.Equal(t, "applied", outcome.Policy())
	response := &sttv1.TranscribeResponse{}
	h.addBatchSpeakerPolicy(response, outcome)
	require.Equal(t, "separated", response.GetPolicyDetails()["speaker_extraction_disposition"])
}

func TestApplyBatchSpeakerPolicyRejectsTerminalNonMatchBelowStreamingWarmup(t *testing.T) {
	cfg := pastWarmupCfg("profile-1")
	cfg.MinDecisionSeconds = 10
	setBatchSpeakerConfig(t, cfg)
	h := &connectHandler{deps: Deps{SpeakerResource: fakeSpeakerResourceWithScore(t, 0.1)}}
	_, outcome, err := h.applyBatchSpeakerPolicy(context.Background(), make([]byte, 32_000), audioformat.CodecPCMS16LE)
	require.NoError(t, err)
	require.NotNil(t, outcome)
	require.False(t, outcome.Allowed)
	require.True(t, outcome.Applied)
	require.Contains(t, outcome.Reason, "speaker")
}

func TestAddBatchSpeakerPolicyExposesDegradedState(t *testing.T) {
	response := &sttv1.TranscribeResponse{}
	h := &connectHandler{}
	h.addBatchSpeakerPolicy(response, &batchSpeakerOutcome{SpeakerVerdict: egress.SpeakerVerdict{Allowed: true, FallbackUsed: true, Reason: "resource unavailable"}})
	require.Equal(t, "degraded", response.GetPolicyDetails()["speaker_policy"])
	require.Equal(t, "verification_unavailable", response.GetPolicyDetails()["speaker_policy_cause"])
	require.Equal(t, "true", response.GetPolicyDetails()["speaker_fallback_used"])
}

func setBatchSpeakerConfig(t *testing.T, cfg pipeline.SpeakerConfig) {
	t.Helper()
	t.Cleanup(resetSpeakerCfg)
	speakerCfgMu.Lock()
	speakerCfg = speakerCfgDoc{
		Enabled: cfg.Enabled, Mode: cfg.Mode, Threshold: cfg.Threshold,
		ProfileIDs: cfg.ProfileIDs, FallbackWithoutVerification: cfg.FallbackWithoutVerification,
		MinDecisionSeconds: cfg.MinDecisionSeconds, ExtractionEnabled: cfg.ExtractionEnabled,
	}
	speakerCfgMu.Unlock()
}

func TestAdvisoryNonMatchIsDegradedEvenWhenVerificationRan(t *testing.T) {
	cfg := pastWarmupCfg("profile-1")
	cfg.Mode = "advisory"
	setBatchSpeakerConfig(t, cfg)
	h := &connectHandler{deps: Deps{SpeakerResource: fakeSpeakerResourceWithScore(t, 0.1)}}
	_, outcome, err := h.applyBatchSpeakerPolicy(context.Background(), make([]byte, 32_000), audioformat.CodecPCMS16LE)
	require.NoError(t, err)
	require.True(t, outcome.Allowed)
	require.True(t, outcome.Applied)
	response := &sttv1.TranscribeResponse{}
	h.addBatchSpeakerPolicy(response, outcome)
	require.Equal(t, "degraded", response.PolicyDetails["speaker_policy"])
}

func TestBatchRejectedCandidateStillVerifiesOriginal(t *testing.T) {
	cfg := pastWarmupCfg("profile-1")
	cfg.ExtractionEnabled = true
	setBatchSpeakerConfig(t, cfg)
	original := make([]byte, 32000)
	separated := make([]byte, len(original))
	separated[1] = 1
	client, uploads := fakeExtractResource(t, separated, true, pipeline.SpeakerVerifyResult{
		NClips: 1, ProfileID: "profile-1", Sufficient: true, Matched: true, Score: cfg.Threshold - .01,
	})
	h := &connectHandler{deps: Deps{SpeakerResource: client}}
	got, out, err := h.applyBatchSpeakerPolicy(t.Context(), original, audioformat.CodecPCMS16LE)
	require.NoError(t, err)
	require.Equal(t, original, got)
	require.Equal(t, 2, uploads.verifyCalls)
	require.Equal(t, audioformat.WAVFromCanonicalPCM(original), uploads.candidate)
	require.False(t, out.Extracted)
	require.Equal(t, "rejected", out.Policy())
}
