package control

import (
	"context"
	"errors"
	"fmt"

	"device-control/strategy"
	"device-control/strategy/androidadb"
)

const maxDeviceTargetSwipeMS = 1000

type DeviceTargetInput struct {
	Kind       string
	X, Y       *int
	EndX, EndY *int
	Width      int
	Height     int
	DurationMS int
}

func (action DeviceTargetInput) valid() bool {
	switch action.Kind {
	case "back", "home":
		return action.X == nil && action.Y == nil && action.EndX == nil && action.EndY == nil &&
			action.Width == 0 && action.Height == 0 && action.DurationMS == 0
	case "tap", "swipe":
		if action.Width <= 0 || action.Height <= 0 || action.Width > deviceTargetPixelLimit/action.Height ||
			!action.contains(action.X, action.Y) {
			return false
		}
		if action.Kind == "tap" {
			return action.EndX == nil && action.EndY == nil && action.DurationMS == 0
		}
		return action.contains(action.EndX, action.EndY) && action.DurationMS >= 1 &&
			action.DurationMS <= maxDeviceTargetSwipeMS &&
			(*action.X != *action.EndX || *action.Y != *action.EndY)
	default:
		return false
	}
}

func (action DeviceTargetInput) contains(x, y *int) bool {
	return x != nil && y != nil && *x >= 0 && *x < action.Width && *y >= 0 && *y < action.Height
}

func (action DeviceTargetInput) checkScreen(ctx context.Context, adapter strategy.Strategy) error {
	if native, ok := adapter.(*androidadb.Adapter); ok {
		display, err := native.ReadWorkspaceDisplay(ctx)
		if err == nil {
			if action.Kind != "back" && action.Kind != "home" && (display.Width != action.Width || display.Height != action.Height) {
				return ErrDeviceTargetFrame
			}
			return nil
		}
		if errors.Is(err, androidadb.ErrWorkspaceDisplayUnready) {
			return ErrDeviceTargetUnavailable
		}
		// Older vendor dumps can omit the focused display fields. Retain the
		// full screen and rotation validation for that compatibility path.
	}
	if action.Kind == "back" || action.Kind == "home" {
		return requireDeviceTargetScreen(ctx, adapter)
	}
	var rotation string
	reader, readsRotation := adapter.(interface {
		ReadDisplayRotation(context.Context) (string, error)
	})
	if action.Kind == "swipe" {
		if !readsRotation {
			return ErrDeviceTargetUnavailable
		}
		current, err := reader.ReadDisplayRotation(ctx)
		if err != nil || current == "" {
			return ErrDeviceTargetUnavailable
		}
		rotation = current
	}
	frame, err := readTargetPNG(ctx, adapter)
	if err != nil {
		return err
	}
	if frame.Width != action.Width || frame.Height != action.Height {
		return ErrDeviceTargetFrame
	}
	if action.Kind == "swipe" {
		current, err := reader.ReadDisplayRotation(ctx)
		if err != nil || current == "" {
			return ErrDeviceTargetUnavailable
		}
		if current != rotation {
			return ErrDeviceTargetFrame
		}
	}
	return nil
}

func (action DeviceTargetInput) actuation(causationID string) strategy.Actuation {
	event := strategy.Actuation{CausationID: causationID}
	switch action.Kind {
	case "back":
		event.Key = &strategy.KeyEvent{Kind: "press", Key: "KEYCODE_BACK"}
	case "home":
		event.Key = &strategy.KeyEvent{Kind: "press", Key: "KEYCODE_HOME"}
	case "tap", "swipe":
		event.Pointer = &strategy.PointerEvent{Kind: action.Kind, X: float64(*action.X), Y: float64(*action.Y)}
		if action.Kind == "swipe" {
			event.Pointer.Button = fmt.Sprintf("%d,%d", *action.EndX, *action.EndY)
			event.Pointer.DurationMS = action.DurationMS
		}
	}
	return event
}
