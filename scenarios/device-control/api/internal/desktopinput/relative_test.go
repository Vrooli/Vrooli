package desktopinput

import (
	"math"
	"testing"

	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
)

func TestRelativePointerBoundsAndButtonShape(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    *desktopv1.PointerAction
		want bool
	}{
		{"nil", nil, false},
		{"move", &desktopv1.PointerAction{DisplayId: "d", Kind: desktopv1.PointerAction_KIND_RELATIVE_MOVE, X: -2048, Y: 1}, true},
		{"too large", &desktopv1.PointerAction{DisplayId: "d", Kind: desktopv1.PointerAction_KIND_RELATIVE_MOVE, X: 2049}, false},
		{"nonfinite", &desktopv1.PointerAction{DisplayId: "d", Kind: desktopv1.PointerAction_KIND_RELATIVE_MOVE, X: math.NaN()}, false},
		{"no motion", &desktopv1.PointerAction{DisplayId: "d", Kind: desktopv1.PointerAction_KIND_RELATIVE_MOVE}, false},
		{"button", &desktopv1.PointerAction{DisplayId: "d", Kind: desktopv1.PointerAction_KIND_RELATIVE_DOWN, Button: desktopv1.PointerAction_BUTTON_PRIMARY}, true},
		{"button with delta", &desktopv1.PointerAction{DisplayId: "d", Kind: desktopv1.PointerAction_KIND_RELATIVE_UP, Button: desktopv1.PointerAction_BUTTON_PRIMARY, X: 1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := RelativePointer(tc.p); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
