package stt

import (
	"math"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func TestSpeakerThresholdValidationBeforeCommit(t *testing.T) {
	resetSpeakerCfg()
	t.Cleanup(resetSpeakerCfg)
	store := newSpeakerCfgStoreT(t)
	client := newSTTClient(t, Deps{SpeakerConfig: store})
	update := func(threshold float64) error {
		_, err := client.UpdateSpeakerConfig(t.Context(), connect.NewRequest(&sttv1.UpdateSpeakerConfigRequest{
			Config:     &sttv1.SpeakerConfig{Threshold: threshold},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"threshold"}},
		}))
		return err
	}
	const saved = .40000049
	require.NoError(t, update(saved))
	for _, bad := range []float64{-.1, 1.01, math.NaN(), math.Inf(1)} {
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(update(bad)))
		require.Equal(t, saved, currentSpeakerPolicyConfig().Threshold)
	}
	resetSpeakerCfg()
	loadPersistedSpeakerCfg(t.Context(), store, nil)
	require.Equal(t, saved, currentSpeakerPolicyConfig().Threshold)
}

func TestSessionTuningRejectedAtomically(t *testing.T) {
	resetSpeakerCfg()
	t.Cleanup(resetSpeakerCfg)
	store := newSpeakerCfgStoreT(t)
	client := newSTTClient(t, Deps{SpeakerConfig: store})
	update := func(seconds, alpha float64, paths ...string) error {
		_, err := client.UpdateSpeakerConfig(t.Context(), connect.NewRequest(&sttv1.UpdateSpeakerConfigRequest{
			Config:     &sttv1.SpeakerConfig{MinDecisionSeconds: seconds, ScoreSmoothing: alpha},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: paths},
		}))
		return err
	}
	const window = "min_decision_seconds"
	const smoothing = "score_smoothing"
	require.NoError(t, update(0, 0, window, smoothing))
	require.NoError(t, update(2.25, 1, window, smoothing))
	for _, v := range [][2]float64{{-1, .6}, {1, -.1}, {1, 1.01}, {math.NaN(), .1}, {1, math.NaN()}, {math.Inf(1), 1}, {1, math.Inf(-1)}} {
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(update(v[0], v[1], window, smoothing)), v)
		require.Equal(t, 2.25, currentSpeakerPolicyConfig().MinDecisionSeconds)
		require.Equal(t, 1., currentSpeakerPolicyConfig().ScoreSmoothing)
	}
	resetSpeakerCfg()
	loadPersistedSpeakerCfg(t.Context(), store, nil)
	require.Equal(t, 2.25, currentSpeakerPolicyConfig().MinDecisionSeconds)
	require.Equal(t, 1., currentSpeakerPolicyConfig().ScoreSmoothing)
	require.NoError(t, update(math.NaN(), .7, smoothing))
	require.Equal(t, 2.25, currentSpeakerPolicyConfig().MinDecisionSeconds)
}
