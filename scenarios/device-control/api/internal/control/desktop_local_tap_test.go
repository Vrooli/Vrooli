package control

import (
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"math"
	"testing"
)

func TestDesktopResolvedTap(t *testing.T) {
	for _, p := range []strategy.PointerEvent{
		{Kind: "semantic-target", X: 320, Y: 160},
		{Kind: "tap", X: .5, Y: .25, Normalized: true},
	} {
		got, err := desktopTapInput(p, 640, 640)
		if err != nil || got.Kind != "tap" || *got.X != 320 || *got.Y != 160 {
			t.Fatalf("resolved pointer: %+v %v", got, err)
		}
	}
	for _, p := range []strategy.PointerEvent{
		{Kind: "semantic-target", X: 640}, {Kind: "semantic-target", Y: math.NaN()}, {Kind: "swipe"},
	} {
		if _, err := desktopTapInput(p, 640, 640); err == nil {
			t.Fatal("invalid pointer accepted")
		}
	}
}
