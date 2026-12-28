package sttchain_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/whisperinfo"
	whisperinfomocks "audio-tools/testsupport/stt/whisperinfo/mocks"
)

func TestChainLocalBatchModelHelpers(t *testing.T) {
	var nilChain *sttchain.Chain
	require.False(t, nilChain.SupportsLocalBatchModel("any"))
	require.Empty(t, nilChain.DefaultLocalBatchModel())
	require.Nil(t, nilChain.AttachedCompositionFailure(context.Background(), "whisper-local"))
	require.False(t, nilChain.LocalEngineServiceable(context.Background(), "whisper-local"))

	backend := &batchBackendStub{available: true, serviceable: true, model: "fixture/model"}
	provider := sttchain.NewBatchProvider("fixture", backend, nil)
	chain := sttchain.NewChain(sttchain.Options{
		EnableLocal: true,
		Local:       sttchain.NewLocalProvider(nil),
		BatchModels: map[string]sttchain.Provider{"fixture-model": provider},
	})
	require.True(t, chain.SupportsLocalBatchModel("fixture-model"))
	require.False(t, chain.SupportsLocalBatchModel("missing"))
	require.NotEmpty(t, chain.DefaultLocalBatchModel())
	require.Nil(t, chain.AttachedCompositionFailure(context.Background(), "whisper-local"))

	disabled := sttchain.NewChain(sttchain.Options{EnableLocal: false, BatchModels: map[string]sttchain.Provider{"fixture-model": provider}})
	require.False(t, disabled.SupportsLocalBatchModel("fixture-model"))
}

func TestWhisperBatchBindingFollowsWorker(t *testing.T) {
	info := &whisperinfomocks.FakeClient{}
	local := sttchain.NewLocalProviderWith(nil, nil, info)
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, Local: local})
	for _, id := range []string{"whisper-small", "whisper-medium", whisperinfo.ModelUnknown, "whisper-not-declared", "whisper-small"} {
		info.Info.ModelID = id
		for _, candidate := range []string{"whisper-small", "whisper-medium", whisperinfo.ModelUnknown, "whisper-not-declared"} {
			ok := candidate == id && (id == "whisper-small" || id == "whisper-medium")
			require.Equal(t, ok, chain.SupportsLocalBatchModel(candidate), "%s requested on %s", candidate, id)
			_, err := chain.Execute(t.Context(), sttchain.Request{Model: candidate})
			if ok {
				require.ErrorIs(t, err, sttchain.ErrUnaryModelUnavailable)
			} else {
				require.ErrorIs(t, err, sttchain.ErrUnaryModelUnconfigured)
			}
		}
	}
}

type cancelingProbe struct {
	batchBackendStub
	cancel context.CancelFunc
	probes int
}

func (b *cancelingProbe) IsAvailable(context.Context) bool {
	b.probes++
	b.cancel()
	return b.available
}

func TestPinnedCancellationStopsBeforeInference(t *testing.T) {
	for _, tc := range []struct {
		name               string
		preCanceled, ready bool
		probes             int
	}{
		{"before probe", true, true, 0},
		{"during successful probe", false, true, 1},
		{"during failed probe", false, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			backend := &cancelingProbe{batchBackendStub: batchBackendStub{available: tc.ready, model: "fixture"}, cancel: cancel}
			provider := sttchain.NewBatchProvider("fixture", backend, nil)
			chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, BatchModels: map[string]sttchain.Provider{"fixture": provider}})
			if tc.preCanceled {
				cancel()
			}
			_, err := chain.Execute(ctx, sttchain.Request{Model: "fixture"})
			require.Equal(t, tc.probes, backend.probes)
			require.Zero(t, backend.calls)
			require.ErrorIs(t, err, context.Canceled)
		})
	}
}
