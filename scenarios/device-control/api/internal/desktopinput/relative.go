// Package desktopinput owns validation shared by desktop input boundaries.
package desktopinput

import (
	"math"

	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
)

// RelativePointer validates bounded, display-scoped relative motion and buttons.
// The caller must separately verify the display against its current lease.
func RelativePointer(p *desktopv1.PointerAction) bool {
	if p == nil || p.DisplayId == "" || len(p.DisplayId) > 256 || math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) {
		return false
	}
	if p.Kind == desktopv1.PointerAction_KIND_RELATIVE_MOVE {
		return p.Button == desktopv1.PointerAction_BUTTON_UNSPECIFIED && math.Abs(p.X) <= 2048 && math.Abs(p.Y) <= 2048 && (p.X != 0 || p.Y != 0)
	}
	return (p.Kind == desktopv1.PointerAction_KIND_RELATIVE_DOWN || p.Kind == desktopv1.PointerAction_KIND_RELATIVE_UP) && p.X == 0 && p.Y == 0 && p.Button >= desktopv1.PointerAction_BUTTON_PRIMARY && p.Button <= desktopv1.PointerAction_BUTTON_MIDDLE
}
