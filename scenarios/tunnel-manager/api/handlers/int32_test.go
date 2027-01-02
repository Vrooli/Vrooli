package handlers

import (
	"math"
	"testing"
)

func TestInt32SaturatesWithoutWrapping(t *testing.T) {
	for _, tc := range []struct {
		in   int
		want int32
	}{
		{math.MinInt, math.MinInt32},
		{math.MinInt32, math.MinInt32},
		{-1, -1},
		{0, 0},
		{65535, 65535},
		{math.MaxInt32, math.MaxInt32},
		{math.MaxInt, math.MaxInt32},
	} {
		if got := Int32(tc.in); got != tc.want {
			t.Errorf("Int32(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
