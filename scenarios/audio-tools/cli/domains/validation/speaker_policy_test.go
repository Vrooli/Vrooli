package validation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
	experimentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment/experiment_v1connect"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
)

type policySTT struct {
	sttconnect.STTServiceClient
	admin                    *policyAdmin
	baseline, negative       *sttv1.TranscribeResponse
	baselineErr, negativeErr error
	native, rejected         []*sttv1.TranscribeStreamEvent
	streamErr                error
}

func (f *policySTT) Transcribe(_ context.Context, req *connect.Request[sttv1.TranscribeRequest]) (*connect.Response[sttv1.TranscribeResponse], error) {
	if !bytes.Equal(f.admin.audio, req.Msg.GetAudio()) || req.Msg.GetFormat() != commonv1.AudioFormat_AUDIO_FORMAT_WAV {
		return nil, errors.New("unexpected batch request payload")
	}
	if f.admin.negative {
		if f.negative == nil {
			return nil, f.negativeErr
		}
		return connect.NewResponse(f.negative), f.negativeErr
	}
	return connect.NewResponse(f.baseline), f.baselineErr
}

func (f *policySTT) ListEngines(context.Context, *connect.Request[sttv1.ListEnginesRequest]) (*connect.Response[sttv1.ListEnginesResponse], error) {
	return connect.NewResponse(&sttv1.ListEnginesResponse{Engines: []*sttv1.EngineInfo{{Id: "sherpa-streaming", Available: true, IsActive: true, Verdict: "selected"}}}), nil
}

type policyAdmin struct {
	sttconnect.STTAdminServiceClient
	config      *sttv1.SpeakerConfig
	audio       []byte
	negative    bool
	failRestore bool
	updates     []*sttv1.SpeakerConfig
}

func (f *policyAdmin) GetSpeakerConfig(context.Context, *connect.Request[sttv1.GetSpeakerConfigRequest]) (*connect.Response[sttv1.GetSpeakerConfigResponse], error) {
	return connect.NewResponse(&sttv1.GetSpeakerConfigResponse{Config: f.config}), nil
}

func (f *policyAdmin) UpdateSpeakerConfig(_ context.Context, req *connect.Request[sttv1.UpdateSpeakerConfigRequest]) (*connect.Response[sttv1.UpdateSpeakerConfigResponse], error) {
	f.updates = append(f.updates, req.Msg.GetConfig())
	paths := req.Msg.GetUpdateMask().GetPaths()
	profiles := req.Msg.GetConfig().GetProfileIds()
	if f.failRestore && len(paths) > 3 && len(profiles) == 1 && profiles[0] == "original" {
		return nil, errors.New("restore unavailable")
	}
	if len(paths) == 3 {
		f.negative = true
	}
	if len(paths) > 3 {
		f.negative = false
	}
	return connect.NewResponse(&sttv1.UpdateSpeakerConfigResponse{Config: req.Msg.GetConfig()}), nil
}

type policyExperiment struct {
	experimentconnect.ExperimentServiceClient
	recorded *experimentv1.QualificationEvidence
}

func (f *policyExperiment) RecordQualificationEvidence(_ context.Context, req *connect.Request[experimentv1.RecordQualificationEvidenceRequest]) (*connect.Response[experimentv1.RecordQualificationEvidenceResponse], error) {
	f.recorded = req.Msg.GetEvidence()
	return connect.NewResponse(&experimentv1.RecordQualificationEvidenceResponse{}), nil
}

func runPolicyHarness(t *testing.T, mutate func(*policySTT)) (error, *policyAdmin, *policyExperiment, *bytes.Buffer) {
	t.Helper()
	app, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "speaker-policy-test", Version: "test", Description: "test", DefaultAPIBase: "http://127.0.0.1", AllowAnonymous: true})
	require.NoError(t, err)
	ctx, out := cliapptest.NewCapturedRunContext(app, cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "device-profile"}}}, cliapptest.TestRunContextOptions{JSON: true})
	audio := []byte("audio bytes must not enter receipt")
	admin := &policyAdmin{config: &sttv1.SpeakerConfig{Mode: sttv1.SpeakerMode_SPEAKER_MODE_ADVISORY, ProfileIds: []string{"original"}, Threshold: .8}, audio: audio}
	done := func(text string) *sttv1.TranscribeStreamEvent {
		return &sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Done{Done: &sttv1.StreamDone{
			ProviderId: "sherpa-stt", ModelId: "zipformer-en-2023-06-26",
			TerminalReason: "completed", ProcessedEndSample: int64(len(audio) / 2), FinalText: text,
		}}}
	}
	stt := &policySTT{
		admin: admin,
		baseline: &sttv1.TranscribeResponse{
			Text: "private transcript", ProviderId: "whisper-stt", ModelId: "whisper-large-v3-turbo",
			PolicyDetails: map[string]string{"speaker_policy": "degraded", "speaker_fallback_used": "true", "speaker_verification_applied": "false"},
		},
		negative: &sttv1.TranscribeResponse{
			Filtered: true, FilterReason: "speaker verification failed",
			PolicyDetails: map[string]string{"speaker_policy": "rejected", "speaker_fallback_used": "false", "speaker_verification_applied": "false"},
		},
		native: []*sttv1.TranscribeStreamEvent{
			{Event: &sttv1.TranscribeStreamEvent_Segment{Segment: &sttv1.StreamSegment{Text: "private transcript", SpeakerPolicy: "degraded"}}},
			done("private transcript"),
		},
		rejected: []*sttv1.TranscribeStreamEvent{
			{Event: &sttv1.TranscribeStreamEvent_SpeakerRejection{SpeakerRejection: &sttv1.StreamSpeakerRejection{Reason: "speaker verification failed"}}},
			done(""),
		},
	}
	if mutate != nil {
		mutate(stt)
	}
	exp := &policyExperiment{}
	now := time.Date(2026, 11, 21, 10, 0, 0, 123456789, time.UTC)
	h := newHandlersWithClock(app, func() time.Time {
		now = now.Add(time.Second)
		return now
	})
	runner := func(_ context.Context, got []byte, _ func() time.Time, skip bool) (speakerStreamObservation, error) {
		if !bytes.Equal(audio, got) || skip {
			return speakerStreamObservation{}, errors.New("unexpected stream request")
		}
		events, end := stt.native, io.EOF
		if admin.negative {
			events = stt.rejected
			if stt.streamErr != nil {
				end = stt.streamErr
			}
		}
		return readSpeakerStream(func() (*sttv1.TranscribeStreamEvent, error) {
			if len(events) == 0 {
				return nil, end
			}
			event := events[0]
			events = events[1:]
			return event, nil
		}, int64(len(audio)/2))
	}
	err = h.runSpeakerPolicyWithClients(ctx, audio, "build-test", stt, runner, admin, exp)
	return err, admin, exp, out
}

func TestRunSpeakerPolicyRestoresAndRecordsPayloadFreeReceipt(t *testing.T) {
	err, admin, exp, out := runPolicyHarness(t, nil)
	require.NoError(t, err)
	require.Len(t, admin.updates, 3)
	probe := admin.updates[0]
	require.True(t, probe.GetEnabled())
	require.Equal(t, sttv1.SpeakerMode_SPEAKER_MODE_FILTER, probe.GetMode())
	require.True(t, probe.GetFallbackWithoutVerification())
	require.Len(t, probe.GetProfileIds(), 1)
	require.Contains(t, probe.GetProfileIds()[0], "-unregistered")
	require.Equal(t, probe.GetProfileIds(), admin.updates[1].GetProfileIds())
	require.False(t, admin.updates[1].GetFallbackWithoutVerification())
	require.Equal(t, "original", admin.updates[2].GetProfileIds()[0])
	require.NotNil(t, exp.recorded)
	require.True(t, exp.recorded.GetPassed())
	require.Equal(t, "sherpa-streaming", exp.recorded.GetEngineId())
	require.Equal(t, "zipformer-en-2023-06-26", exp.recorded.GetModelId())
	require.NotContains(t, exp.recorded.GetMachineJson(), "audio bytes")
	require.NotContains(t, exp.recorded.GetMachineJson(), "private transcript")
	var receipt map[string]any
	require.NoError(t, json.Unmarshal([]byte(exp.recorded.GetMachineJson()), &receipt))
	require.Equal(t, "native", receipt["execution_lane"])
	require.Equal(t, false, receipt["simulated_as_native"])
	require.Equal(t, "2026-11-21T10:00:02.123456789Z", receipt["observed_at"])
	require.Equal(t, receipt["observed_at"], exp.recorded.GetObservedAt().AsTime().Format(time.RFC3339Nano))
	require.Contains(t, exp.recorded.GetArtifactRef(), "20261121T100002.123456789Z")
	require.Equal(t, map[string]any{
		"target_id": "speaker-policy", "target_revision": acceptanceTargetRevision, "method": "audio-tools-acceptance-v2",
		"receipt_reference": exp.recorded.GetArtifactRef(), "execution_lane": "native", "simulated_as_native": false,
		"in_band": true, "negative_controls_passed": true,
	}, receipt["acceptance"].(map[string]any)["speaker-policy"])
	cell := receipt["provider_cell"].(map[string]any)
	require.Equal(t, "sherpa-streaming", cell["engine_id"])
	require.Equal(t, "sherpa-stt", cell["provider_id"])
	require.Equal(t, "zipformer-en-2023-06-26", cell["model_id"])
	details := receipt["details"].(map[string]any)
	require.Equal(t, "whisper-stt", details["batch_provider_id"])
	require.Equal(t, "whisper-large-v3-turbo", details["batch_model_id"])
	require.Equal(t, "unregistered-profile-degraded-then-fail-closed", details["verification_probe"])
	require.Equal(t, "rejected", details["negative_batch_state"])
	require.Equal(t, float64(1), details["negative_native_rejections"])
	require.NotContains(t, out.String(), "private transcript")
}

func TestRunSpeakerPolicyRestoresOnEarlyFailureWithoutEvidence(t *testing.T) {
	err, admin, exp, _ := runPolicyHarness(t, func(f *policySTT) { f.baselineErr = errors.New("unavailable") })
	require.ErrorContains(t, err, "speaker-policy batch baseline")
	require.Len(t, admin.updates, 2)
	require.Equal(t, "original", admin.updates[1].GetProfileIds()[0])
	require.Nil(t, exp.recorded)
}

func TestRunSpeakerPolicyFailsNegativeLeakAndRestores(t *testing.T) {
	err, admin, exp, _ := runPolicyHarness(t, func(f *policySTT) { f.negative.Text = "leaked" })
	require.ErrorContains(t, err, "negative batch control emitted text")
	require.Len(t, admin.updates, 3)
	require.Equal(t, "original", admin.updates[2].GetProfileIds()[0])
	require.Nil(t, exp.recorded)
}

func TestRunSpeakerPolicyDoesNotRecordWhenRestoreFails(t *testing.T) {
	err, _, exp, _ := runPolicyHarness(t, func(f *policySTT) { f.admin.failRestore = true })
	require.ErrorContains(t, err, "restore speaker config")
	require.Nil(t, exp.recorded)
}

func TestRunSpeakerPolicyRequiresDegradedFallbackAndExplicitRejection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*policySTT)
	}{
		{"silent batch baseline", func(f *policySTT) { f.baseline.Text = " " }},
		{"filtered batch baseline", func(f *policySTT) { f.baseline.Filtered = true }},
		{"applied batch baseline", func(f *policySTT) { f.baseline.PolicyDetails["speaker_policy"] = "applied" }},
		{"missing fallback", func(f *policySTT) { delete(f.baseline.PolicyDetails, "speaker_fallback_used") }},
		{"missing segment policy", func(f *policySTT) { f.native[0].GetSegment().SpeakerPolicy = "" }},
		{"applied segment", func(f *policySTT) { f.native[0].GetSegment().SpeakerPolicy = "applied" }},
		{"whitespace provider identity", func(f *policySTT) { f.native[1].GetDone().ProviderId = " " }},
		{"no baseline transcript", func(f *policySTT) { f.native[1].GetDone().FinalText = "" }},
		{"baseline rejected", func(f *policySTT) { f.native = f.rejected }},
		{"batch transport error even with rejection", func(f *policySTT) { f.negativeErr = context.DeadlineExceeded }},
		{"missing batch", func(f *policySTT) { f.negative = nil }},
		{"empty batch", func(f *policySTT) { f.negative = &sttv1.TranscribeResponse{} }},
		{"silence filter", func(f *policySTT) { f.negative.PolicyDetails = nil }},
		{"unfiltered rejection", func(f *policySTT) { f.negative.Filtered = false }},
		{"wrong batch policy", func(f *policySTT) { f.negative.PolicyDetails["speaker_policy"] = "degraded" }},
		{"missing rejection metadata", func(f *policySTT) { delete(f.negative.PolicyDetails, "speaker_fallback_used") }},
		{"batch fallback", func(f *policySTT) { f.negative.PolicyDetails["speaker_fallback_used"] = "true" }},
		{"contradictory verification", func(f *policySTT) { f.negative.PolicyDetails["speaker_verification_applied"] = "true" }},
		{"word leak", func(f *policySTT) { f.negative.WordTimestamps = []*sttv1.WordTimestamp{{Word: "private transcript"}} }},
		{"stream transport after rejection", func(f *policySTT) { f.streamErr = io.ErrUnexpectedEOF }},
		{"stream error event", func(f *policySTT) {
			f.rejected[1].Event = &sttv1.TranscribeStreamEvent_Error{Error: &sttv1.StreamError{Code: "provider_failure"}}
		}},
		{"missing rejection", func(f *policySTT) { f.rejected = f.rejected[1:] }},
		{"empty rejection", func(f *policySTT) { f.rejected[0].GetSpeakerRejection().Reason = "" }},
		{"rejected with fallback", func(f *policySTT) { f.rejected[0].GetSpeakerRejection().FallbackUsed = true }},
		{"segment leak", func(f *policySTT) { f.rejected = append(f.native[:1:1], f.rejected...) }},
		{"preview leak", func(f *policySTT) {
			preview := &sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Partial{Partial: &sttv1.StreamPartial{Text: "private transcript"}}}
			f.rejected = append([]*sttv1.TranscribeStreamEvent{preview}, f.rejected...)
		}},
		{"final leak", func(f *policySTT) { f.rejected[1].GetDone().FinalText = "private transcript" }},
		{"review leak", func(f *policySTT) { f.rejected[1].GetDone().ReviewText = "private transcript" }},
		{"truncated stream", func(f *policySTT) { f.rejected = f.rejected[:1] }},
		{"failed terminal", func(f *policySTT) { f.rejected[1].GetDone().TerminalReason = "pipeline_failed" }},
		{"partial coverage", func(f *policySTT) { f.rejected[1].GetDone().ProcessedEndSample-- }},
		{"wrong provider", func(f *policySTT) { f.rejected[1].GetDone().ProviderId = "different" }},
		{"unary fallback", func(f *policySTT) { f.rejected[1].GetDone().FellBackToUnary = true }},
		{"silence", func(f *policySTT) { f.rejected[1].GetDone().NoSpeechDetected = true }},
		{"extra event", func(f *policySTT) { f.rejected = append(f.rejected, f.rejected[1]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err, admin, exp, out := runPolicyHarness(t, tc.mutate)
			require.Error(t, err)
			require.NotContains(t, err.Error(), "private transcript")
			require.Nil(t, exp.recorded)
			require.Empty(t, out.String())
			require.Equal(t, admin.config.GetProfileIds(), admin.updates[len(admin.updates)-1].GetProfileIds())
		})
	}
}
