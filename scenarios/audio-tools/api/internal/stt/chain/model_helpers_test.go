package sttchain_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt/chain"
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
