package strategy

import (
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt/chain"
)

func TestStrategyKinds(t *testing.T) {
	require.Equal(t, sttchain.StrategyBuffered, (&BufferedFallback{}).Kind())
	require.Equal(t, sttchain.StrategyOverlapAgree, (&OverlapAgree{}).Kind())
	require.Equal(t, sttchain.StrategyPassthrough, (&Passthrough{}).Kind())
	require.Equal(t, sttchain.StrategyVADSegment, (&VADSegmenter{}).Kind())
}
