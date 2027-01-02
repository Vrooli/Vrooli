package profileshandler

import (
	"math"
	"slices"
	"testing"
)

func TestTierNumbersMustBeExactInt32(t *testing.T) {
	got := jsonToInt32Slice([]any{float64(1.5), 2, math.Inf(1), math.NaN(), float64(math.MaxInt32) + 1, float64(math.MinInt32) - 1, int32(3)})
	if !slices.Equal(got, []int32{2, 3}) {
		t.Fatal(got)
	}
}
