package stt

import (
	"bytes"
	"context"
	"io"
	"testing"

	"audio-tools/internal/audioformat"
	afmocks "audio-tools/testsupport/audioformat/mocks"
	"audio-tools/internal/logx"
	"audio-tools/internal/stt/chain"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/internal/stt/diarization"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

type diarizationFixture struct {
	turns    []diarization.Turn
	payload  []byte
	filename string
	err      error
}

func (f *diarizationFixture) Diarize(_ context.Context, audio io.Reader, filename string) ([]diarization.Turn, error) {
	f.filename = filename
	f.payload, f.err = io.ReadAll(audio)
	if f.err != nil {
		return nil, f.err
	}
	return f.turns, f.err
}

func TestDiarizeRecordingStreamsExistingWAV(t *testing.T) {
	wav := audioformat.WAVFromCanonicalPCM([]byte{1, 0, 2, 0})
	client := &diarizationFixture{turns: []diarization.Turn{{Start: 0, End: 1, Speaker: 1}}}
	h := &connectHandler{deps: Deps{Diarization: client, Logger: logx.Std{}}}

	turns, err := h.diarizeRecording(context.Background(), audioformat.CodecWAV, bytes.NewReader(wav), bytes.NewReader(wav), int64(len(wav)))
	require.NoError(t, err)
	require.Equal(t, client.turns, turns)
	require.Equal(t, "recording.wav", client.filename)
	require.Equal(t, wav, client.payload)
}

func TestDiarizeRecordingWrapsCanonicalPCMInBoundedWAVSpool(t *testing.T) {
	pcm := bytes.Repeat([]byte{1, 0}, 160)
	client := &diarizationFixture{}
	h := &connectHandler{deps: Deps{Diarization: client, Engine: audioformat.New(), Logger: logx.Std{}}}

	_, err := h.diarizeRecording(context.Background(), audioformat.CodecPCMS16LE, bytes.NewReader(pcm), bytes.NewReader(pcm), int64(len(pcm)))
	require.NoError(t, err)
	require.Equal(t, "recording.wav", client.filename)
	require.Equal(t, audioformat.WAVFromCanonicalPCM(pcm), client.payload)
}

func TestAttachDiarizationPreservesOverlapAndLeavesAmbiguousWordsUnattributed(t *testing.T) {
	result := &sttv1.TranscribeResponse{DurationSeconds: 1.2, WordTimestamps: []*sttv1.WordTimestamp{
		{Word: "hello", StartSeconds: 0.1, EndSeconds: 0.4},
		{Word: "overlap", StartSeconds: 0.5, EndSeconds: 0.7},
		{Word: "there", StartSeconds: 0.8, EndSeconds: 1.1},
	}}
	attachDiarization(result, []diarization.Turn{
		{Start: 0, End: 0.6, Speaker: 1},
		{Start: 0.6, End: 0.8, Speaker: 2},
		{Start: 0.6, End: 1.2, Speaker: 2},
	})

	require.Equal(t, "speaker_1", result.WordTimestamps[0].GetSpeakerId())
	require.Empty(t, result.WordTimestamps[1].GetSpeakerId())
	require.Equal(t, "speaker_2", result.WordTimestamps[2].GetSpeakerId())
	require.Len(t, result.GetDiarizationTurns(), 3)
	require.Equal(t, diarizationAvailable, result.GetPolicyDetails()[diarizationOutcomeKey])
	require.Equal(t, diarizationPartial, result.GetPolicyDetails()["recording_speaker_attribution"])
}

func TestAttachDiarizationWithholdsTurnsBeyondRecordingDuration(t *testing.T) {
	result := &sttv1.TranscribeResponse{DurationSeconds: 1, WordTimestamps: []*sttv1.WordTimestamp{
		{Word: "first", StartSeconds: 0.1, EndSeconds: 0.4},
		{Word: "second", StartSeconds: 0.6, EndSeconds: 0.8},
	}}
	attachDiarization(result, []diarization.Turn{
		{Start: 0, End: 0.5, Speaker: 1},
		{Start: 0.5, End: 120, Speaker: 2},
	})

	require.Equal(t, "speaker_1", result.GetWordTimestamps()[0].GetSpeakerId())
	require.Empty(t, result.GetWordTimestamps()[1].GetSpeakerId(), "an out-of-range turn must not label in-range words")
	require.Len(t, result.GetDiarizationTurns(), 1, "the valid in-range turn should be preserved")
	require.Equal(t, diarizationPartial, result.GetPolicyDetails()[diarizationOutcomeKey])
	require.Equal(t, diarizationPartial, result.GetPolicyDetails()["recording_speaker_attribution"])
}

func TestAttachDiarizationClampsSmallTailRoundingAndFailsClosedWithoutDuration(t *testing.T) {
	t.Run("small tail rounding", func(t *testing.T) {
		result := &sttv1.TranscribeResponse{DurationSeconds: 1}
		attachDiarization(result, []diarization.Turn{{Start: 0.2, End: 1.01, Speaker: 1}})

		require.Len(t, result.GetDiarizationTurns(), 1)
		require.InDelta(t, 1, result.GetDiarizationTurns()[0].GetEndSeconds(), 1e-9)
		require.Equal(t, diarizationPartial, result.GetPolicyDetails()[diarizationOutcomeKey])
	})

	t.Run("unknown source duration", func(t *testing.T) {
		result := &sttv1.TranscribeResponse{
			WordTimestamps: []*sttv1.WordTimestamp{{Word: "hello", StartSeconds: 0.1, EndSeconds: 0.4}},
		}
		attachDiarization(result, []diarization.Turn{{Start: 0, End: 120, Speaker: 1}})

		require.Empty(t, result.GetDiarizationTurns())
		require.Empty(t, result.GetWordTimestamps()[0].GetSpeakerId())
		require.Equal(t, diarizationPartial, result.GetPolicyDetails()[diarizationOutcomeKey])
		require.Equal(t, diarizationUnavailable, result.GetPolicyDetails()["recording_speaker_attribution"])
	})
}

func TestDiarizedWordSpeakerLeavesMeaningfulCompetingOverlapUnknown(t *testing.T) {
	got := diarization.WordSpeaker(0, 1, []diarization.Turn{
		{Start: 0, End: 0.75, Speaker: 1},
		{Start: 0.45, End: 0.8, Speaker: 2},
	})
	require.Empty(t, got, "a longer turn must not win when another speaker overlaps a meaningful part of the word")
}

func TestDiarizedWordSpeakerTreatsCompetingCoverageThresholdAsUnknown(t *testing.T) {
	got := diarization.WordSpeaker(0, 1, []diarization.Turn{
		{Start: 0, End: 0.7, Speaker: 1},
		{Start: 0.5, End: 1, Speaker: 2},
	})
	require.Empty(t, got, "a competing speaker at the threshold is ambiguous")
}

func TestDiarizedWordSpeakerKeepsAttributionAcrossSmallBoundaryOverlap(t *testing.T) {
	got := diarization.WordSpeaker(0, 1, []diarization.Turn{
		{Start: 0, End: 0.85, Speaker: 1},
		{Start: 0.8, End: 1.2, Speaker: 2},
	})
	require.Equal(t, "speaker_1", got, "brief boundary overlap should not suppress a strong majority attribution")
}

func TestAttachDiarizationReportsTurnsOnlyWithoutTimedWords(t *testing.T) {
	result := &sttv1.TranscribeResponse{Text: "transcript without word timestamps", DurationSeconds: 1.1}
	attachDiarization(result, []diarization.Turn{{Start: 0.2, End: 1.1, Speaker: 1}})

	require.Len(t, result.GetDiarizationTurns(), 1)
	require.Equal(t, diarizationAvailable, result.GetPolicyDetails()[diarizationOutcomeKey])
	require.Equal(t, diarizationTurnsOnly, result.GetPolicyDetails()["recording_speaker_attribution"])
}

func TestMarkDiarizationUnavailableIsVisibleToTranscriptClients(t *testing.T) {
	result := &sttv1.TranscribeResponse{Text: "transcript stays available"}
	markDiarizationUnavailable(result)
	require.Equal(t, "transcript stays available", result.GetText())
	require.Equal(t, diarizationUnavailable, result.GetPolicyDetails()[diarizationOutcomeKey])
	require.Equal(t, diarizationUnavailable, result.GetPolicyDetails()["recording_speaker_attribution"])
}

func TestDiarizationOptInSkipsTargetVerificationAndEnablesCheckpointing(t *testing.T) {
	request := &sttv1.TranscribeRequest{DiarizeSpeakers: true}
	require.True(t, skipSpeakerVerification(request), "multi-speaker jobs must transcribe every voice")
	require.True(t, recordingNeedsCheckpointing(request, false, ""), "word-level speaker attribution requires timed local transcription")
	require.False(t, recordingNeedsCheckpointing(&sttv1.TranscribeRequest{}, false, ""))
	require.True(t, recordingNeedsCheckpointing(&sttv1.TranscribeRequest{}, true, ""))
	require.True(t, recordingNeedsCheckpointing(&sttv1.TranscribeRequest{}, false, "sealed-upload"))
}

func TestTranscribeOptInAttachesSpeakerTurnsAndWordIDs(t *testing.T) {
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
	provider.Result = &sttchain.Result{
		Text: "hello", Tier: sttchain.TierLocal, ProviderID: "fake-local", ModelID: "fixture",
		DurationSeconds: 1, Words: []sttchain.TimedWord{{Word: "hello", Start: 0.1, End: 0.5}},
	}
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, BatchModels: map[string]sttchain.Provider{"fixture": provider}})
	diarizer := &diarizationFixture{turns: []diarization.Turn{{Start: 0, End: 1, Speaker: 1}}}
	h := NewConnectHandler(Deps{Chain: chain, Diarization: diarizer, Logger: logx.Std{}, Clock: schedule.System()})
	wav := audioformat.WAVFromCanonicalPCM(bytes.Repeat([]byte{1, 0}, audioformat.CanonicalSampleRate))
	req := connect.NewRequest(&sttv1.TranscribeRequest{
		Audio: wav, Format: commonv1.AudioFormat_AUDIO_FORMAT_WAV,
		DiarizeSpeakers: true,
	})
	req.Header().Set("X-Audio-Model-ID", "fixture")
	req.Header().Set("X-Audio-Provider-Tier", "local")

	got, err := h.Transcribe(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, "hello", got.Msg.GetText())
	require.Equal(t, "speaker_1", got.Msg.GetWordTimestamps()[0].GetSpeakerId())
	require.Equal(t, diarizationAvailable, got.Msg.GetPolicyDetails()[diarizationOutcomeKey])
	require.Len(t, got.Msg.GetDiarizationTurns(), 1)
	require.Equal(t, "recording.wav", diarizer.filename)
	require.Equal(t, wav, diarizer.payload, "without request-scoped denoise diarization must retain the original source")
	require.NotContains(t, got.Msg.GetPolicyDetails(), "ingress_denoise")
}

func TestTranscribeDenoiseOptInUsesSameCanonicalAudioForASRAndDiarization(t *testing.T) {
	pcm := bytes.Repeat([]byte{1, 0}, audioformat.CanonicalSampleRate)
	runner := &afmocks.FakeProcessRunner{}
	engine := audioformat.New(audioformat.WithProcessRunner(runner), audioformat.WithFfmpegProbe(func() bool { return true }))
	var transcribed []byte
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
	provider.TranscribeFn = func(_ context.Context, request sttchain.Request) (*sttchain.Result, error) {
		transcribed = bytes.Clone(request.Audio)
		require.Equal(t, audioformat.CodecPCMS16LE.String(), request.Format)
		return &sttchain.Result{Text: "hello", Tier: sttchain.TierLocal, ProviderID: "fake-local", ModelID: "fixture", DurationSeconds: 1}, nil
	}
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, BatchModels: map[string]sttchain.Provider{"fixture": provider}})
	diarizer := &diarizationFixture{turns: []diarization.Turn{{Start: 0, End: 1, Speaker: 1}}}
	h := NewConnectHandler(Deps{Chain: chain, Engine: engine, Diarization: diarizer, Logger: logx.Std{}, Clock: schedule.System()})
	wav := audioformat.WAVFromCanonicalPCM(pcm)
	req := connect.NewRequest(&sttv1.TranscribeRequest{
		Audio: wav, Format: commonv1.AudioFormat_AUDIO_FORMAT_WAV,
		DiarizeSpeakers: true, DenoiseEnabled: true,
	})
	req.Header().Set("X-Audio-Model-ID", "fixture")
	req.Header().Set("X-Audio-Provider-Tier", "local")

	response, err := h.Transcribe(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, pcm, transcribed)
	require.Equal(t, audioformat.WAVFromCanonicalPCM(transcribed), diarizer.payload)
	require.Equal(t, "true", response.Msg.GetPolicyDetails()["ingress_denoise"])
	require.Equal(t, "hello", response.Msg.GetText())
}
