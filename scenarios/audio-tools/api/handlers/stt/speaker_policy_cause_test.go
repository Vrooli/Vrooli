package stt

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/pipeline"
	"audio-tools/internal/stt/session"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/testsupport/stt/segmenter/testaudio"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func TestSpeakerPolicyCauseOnUploadAndStream(t *testing.T) {
	for _, tc := range []struct {
		name, mode    string
		score         float64
		sufficient    bool
		policy, cause string
	}{
		{"short strict", "filter", 0, false, "rejected", "insufficient_speech"},
		{"short advisory", "advisory", 0, false, "degraded", "insufficient_speech"},
		{"zero score mismatch", "filter", 0, true, "rejected", "speaker_mismatch"},
		{"advisory mismatch", "advisory", .1, true, "degraded", "speaker_mismatch"},
		{"matched original", "filter", .9, true, "degraded", "separation_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := pastWarmupCfg("private-profile")
			cfg.Mode, cfg.ExtractionEnabled = tc.mode, true
			setBatchSpeakerConfig(t, cfg)
			// Separation never succeeds. Only verification of the original
			// audio can decide which cause may reach the caller.
			resource, _ := fakeExtractResource(t, nil, false, pipeline.SpeakerVerifyResult{
				ProfileID: "private-profile", NClips: 1, Score: tc.score, Threshold: cfg.Threshold,
				Matched: tc.score >= cfg.Threshold, Sufficient: tc.sufficient, VoicedSeconds: .2,
			})
			dir := t.TempDir()
			sessions, err := session.NewDiskRegistry(dir, 0)
			require.NoError(t, err)
			p := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
			client := newBidiServiceClient(t, Deps{
				Chain:           sttchain.NewChain(sttchain.Options{EnableLocal: true, BatchModels: map[string]sttchain.Provider{"whisper-small": p}}),
				Selector:        sttpkg.NewSelector(newFakeBatchExecutor("private words")),
				SpeakerResource: resource,
				Sessions:        sessions,
				StreamConfig:    staticStreamConfig{raw: `{"streaming_mode":"off"}`},
			})
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			audio := testaudio.SineSamples(440, 200)
			req := connect.NewRequest(&sttv1.TranscribeRequest{Audio: audio, Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE})
			req.Header().Set("X-Audio-Model-ID", "whisper-small")
			resp, err := client.Transcribe(ctx, req)
			require.NoError(t, err)
			require.Equal(t, tc.policy, resp.Msg.PolicyDetails["speaker_policy"])
			require.Equal(t, tc.cause, resp.Msg.PolicyDetails["speaker_policy_cause"])
			require.Equal(t, tc.policy == "rejected", resp.Msg.Filtered)

			stream := client.TranscribeStream(ctx)
			start := startMsg("speaker-session", "resume-token")
			start.GetStart().InputFormat = req.Msg.Format
			require.NoError(t, sendStream(t, stream, start, chunkMsg(0, audio),
				&sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}}))
			require.NoError(t, stream.CloseRequest())
			events, err := receiveEvents(t, stream)
			require.NoError(t, err)
			var causes []string
			for _, ev := range events {
				if r := ev.GetSpeakerRejection(); r != nil {
					require.Equal(t, "rejected", tc.policy)
					require.NotEmpty(t, r.Reason)
					require.Equal(t, tc.score, r.Score)
					require.Equal(t, cfg.Threshold, r.Threshold)
					causes = append(causes, r.SpeakerPolicyCause)
				}
				if s := ev.GetSegment(); s != nil {
					require.Equal(t, tc.policy, s.SpeakerPolicy)
					causes = append(causes, s.SpeakerPolicyCause)
				}
			}
			require.Equal(t, []string{tc.cause}, causes)
			require.NotNil(t, events[len(events)-1].GetDone())
			if tc.policy == "rejected" {
				require.Empty(t, resp.Msg.Text)
				require.Empty(t, events[len(events)-1].GetDone().GetFinalText())
				require.Zero(t, p.CallCount())
				return
			}
			reopened, err := session.NewDiskRegistry(dir, 0)
			require.NoError(t, err)
			ledger, resumed, err := reopened.Open("speaker-session", "resume-token")
			require.NoError(t, err)
			require.True(t, resumed)
			replay := &captureStreamTransport{}
			_, err = replayCommittedSegments(replay, ledger, 2, map[string]struct{}{})
			require.NoError(t, err)
			require.Len(t, replay.events, 1)
			require.Equal(t, tc.policy, replay.events[0].GetSegment().GetSpeakerPolicy())
			require.Equal(t, tc.cause, replay.events[0].GetSegment().GetSpeakerPolicyCause())
		})
	}
}

func TestUnknownSpeakerPolicyCauseStaysOffWire(t *testing.T) {
	const private = "private backend error"
	require.Empty(t, protoNativeCommit(session.Segment{SpeakerPolicy: "degraded", SpeakerPolicyCause: private}, 2).GetSegment().GetSpeakerPolicyCause())
	require.Empty(t, protoSpeakerRejection(&sttchain.SpeakerRejectionEvent{SpeakerPolicyCause: private}).GetSpeakerRejection().GetSpeakerPolicyCause())
}
