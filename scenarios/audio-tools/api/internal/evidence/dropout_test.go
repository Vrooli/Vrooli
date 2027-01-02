package evidence

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

// A soft, still-varying 60 ms interval has the same old threshold crossing
// as lost packets. Digital gaps still count even between two soft shoulders.
func TestDropoutSeparatesQuietSpeechFromSignalLoss(t *testing.T) {
	for _, sr := range []int{8000, 16000, 24000, 48000} {
		original := make([]float64, sr)
		start, end := sr*2/5, sr*2/5+sr*60/1000
		floor := func(i int) float64 { return .0003 * math.Sin(2*math.Pi*400*float64(i)/float64(sr)) }
		for i := range original {
			gain := math.Max(0, math.Min(1, float64(max(start-i, i-end))/float64(sr/20)))
			original[i] = .2*gain*gain*math.Sin(2*math.Pi*200*float64(i)/float64(sr)) + floor(i)
		}
		read := func(x []float64) float64 {
			m, err := AnalyzeWAV(WAVFromSamples(x, sr))
			require.NoError(t, err)
			return m.DropoutRatio
		}
		require.Zero(t, read(original), "continuous low audio at %d Hz", sr)
		for _, value := range []float64{0, 7.0 / 32768} {
			cut := append([]float64(nil), original...)
			for i := start; i < end; i++ {
				cut[i] = value
			}
			require.GreaterOrEqual(t, read(cut), .06, "lost signal at %d Hz", sr)
		}
		tail := append([]float64(nil), original...)
		clear(tail[sr*9/10:])
		require.GreaterOrEqual(t, read(tail), .10, "abruptly truncated tail at %d Hz", sr)
		// Drop to low residual noise abruptly, starting at a zero crossing.
		for i := sr / 10; i < sr/5; i++ {
			original[i] = floor(i)
		}
		require.GreaterOrEqual(t, read(original), .10, "abrupt loss at %d Hz", sr)
	}
}
