package host

import (
	"context"

	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
)

// Send native input from the very process whose Accessibility permission
// was checked. A button release during cleanup stays at the current cursor.
type quartzEvent struct {
	pointer         *desktopv1.PointerAction
	wheel           *desktopv1.WheelAction
	releaseHere     bool
	code            uint16
	character       rune
	down            bool
	flags, released uint32
}

func (b *Backend) postQuartz(ctx context.Context, event quartzEvent) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if b.quartz == nil {
		return ErrUnavailable
	}
	return b.quartz(event)
}

func (b *Backend) macPointer(ctx context.Context, p *desktopv1.PointerAction) error {
	if p.Kind == desktopv1.PointerAction_KIND_CLICK {
		for _, kind := range []desktopv1.PointerAction_Kind{desktopv1.PointerAction_KIND_DOWN, desktopv1.PointerAction_KIND_UP} {
			point := &desktopv1.PointerAction{Kind: kind, X: p.X, Y: p.Y, Button: p.Button}
			if err := b.postQuartz(ctx, quartzEvent{pointer: point, flags: b.macOSHeldFlags(0, false)}); err != nil {
				return err
			}
		}
		return nil
	}
	if p.Kind == desktopv1.PointerAction_KIND_MOVE && len(b.heldButtons) > 0 {
		// Core Graphics distinguishes dragging from moving. A default drag
		// uses a held primary button, then right, then middle.
		for _, button := range []desktopv1.PointerAction_Button{desktopv1.PointerAction_BUTTON_PRIMARY, desktopv1.PointerAction_BUTTON_SECONDARY, desktopv1.PointerAction_BUTTON_MIDDLE} {
			if b.heldButtons[button] {
				p = &desktopv1.PointerAction{Kind: p.Kind, Button: button, X: p.X, Y: p.Y}
				break
			}
		}
	} else if p.Kind == desktopv1.PointerAction_KIND_MOVE {
		p = &desktopv1.PointerAction{Kind: p.Kind, X: p.X, Y: p.Y}
	}
	return b.postQuartz(ctx, quartzEvent{pointer: p, flags: b.macOSHeldFlags(0, false)})
}
