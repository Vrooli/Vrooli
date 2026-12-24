package control

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	maxDeviceTargetSwipeMS   = 1000
	maxDeviceTargetTextBytes = 4096
)

type DeviceTargetInput struct {
	Kind       string
	Key        string
	Text       string
	X, Y       *int
	EndX, EndY *int
	Width      int
	Height     int
	DurationMS int
}

func (action DeviceTargetInput) noPointerFields() bool {
	return action.X == nil && action.Y == nil && action.EndX == nil && action.EndY == nil &&
		action.Width == 0 && action.Height == 0 && action.DurationMS == 0
}

func (action DeviceTargetInput) valid() bool {
	if action.Kind == "key" {
		return strategy.ValidAndroidKey(action.Key) && action.Text == "" && action.noPointerFields()
	}
	if action.Kind == "text" {
		return action.Key == "" && action.Text != "" && len(action.Text) <= maxDeviceTargetTextBytes && action.noPointerFields()
	}
	if action.keyCode() != "" || action.isVolume() {
		return action.Key == "" && action.Text == "" && action.noPointerFields()
	}
	switch action.Kind {
	case "tap", "swipe":
		if action.Key != "" || action.Text != "" || action.Width <= 0 || action.Height <= 0 ||
			action.Width > deviceTargetPixelLimit/action.Height || !action.contains(action.X, action.Y) {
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

func (action DeviceTargetInput) isVolume() bool {
	return action.volumeKeyCode() != ""
}

func (action DeviceTargetInput) volumeKeyCode() string {
	switch action.Kind {
	case "volume-down":
		return "KEYCODE_VOLUME_DOWN"
	case "volume-up":
		return "KEYCODE_VOLUME_UP"
	case "mute":
		return "KEYCODE_VOLUME_MUTE"
	default:
		return ""
	}
}

func deviceTargetIsTelevision(record devicedomain.Record) bool {
	return mediaClass(record) == strategy.ClassTV
}

func wirelessTVTarget(record devicedomain.Record, route string) bool {
	return route == "wireless" && deviceTargetIsTelevision(record)
}

func (s *Service) deviceTargetVolumeRoute(record devicedomain.Record, action string) (func(context.Context, string) error, string) {
	keyCode := (DeviceTargetInput{Kind: action}).volumeKeyCode()
	if keyCode == "" || !deviceTargetIsTelevision(record) {
		return nil, ""
	}
	// Prefer a current native input route for the on-device volume keys.
	// A LAN remote can acknowledge a key without changing local output.
	if adapter, route := s.deviceTargetRoute(record, false, true); adapter != nil {
		if input, ok := adapter.(strategy.InputActuator); ok {
			return func(ctx context.Context, causationID string) error {
				selected := input
				if scoper, ok := adapter.(strategy.WorkspaceScoper); ok {
					scopedStrategy, err := scoper.ScopeWorkspace(ctx)
					if err != nil {
						return err
					}
					if scopedInput, ok := scopedStrategy.(strategy.InputActuator); ok {
						selected = scopedInput
					}
				}
				return selected.Actuate(ctx, strategy.Actuation{CausationID: causationID, Key: &strategy.KeyEvent{Kind: "press", Key: keyCode}})
			}, route
		}
	}
	current, found, err := s.requireCurrentDeviceObservation(record.ID)
	if err != nil || !found {
		return nil, ""
	}
	now := time.Now().UTC()
	for _, profile := range current.Transports {
		// A receiver-only profile can declare mute without controlling the
		// television's output. Use relative remote-key profiles for these buttons.
		if !profileAvailable(profile) || !strings.EqualFold(profile.Role, "relative-key-actuation") ||
			profile.Capabilities[strategy.CapMedia].Status != strategy.StatusAvailable {
			continue
		}
		if len(profile.Operations) > 0 && !slices.ContainsFunc(profile.Operations, func(operation string) bool {
			return strings.EqualFold(strings.TrimSpace(operation), action)
		}) {
			continue
		}
		observedAt := current.ObservedAt
		if profile.ObservedAt != nil {
			observedAt = *profile.ObservedAt
		}
		if !recentRouteObservation(observedAt, now) {
			continue
		}
		adapter, found := s.strategyForTransportProfile(current, profile)
		if media, ok := adapter.(strategy.MediaController); found && ok {
			return func(ctx context.Context, causationID string) error {
				if closer, ok := adapter.(interface{ Close() error }); ok {
					defer closer.Close()
				}
				return media.ControlMedia(ctx, strategy.MediaCommand{Action: action, CausationID: causationID})
			}, firstNonEmpty(profile.Name, profile.StrategyID)
		}
	}
	return nil, ""
}

func (action DeviceTargetInput) contains(x, y *int) bool {
	return x != nil && y != nil && *x >= 0 && *x < action.Width && *y >= 0 && *y < action.Height
}

func (action DeviceTargetInput) checkScreen(ctx context.Context, adapter strategy.Strategy, tv bool) error {
	if action.keyCode() != "" || action.Kind == "text" {
		return requireDeviceTargetScreen(ctx, adapter, tv)
	}
	if display, err := readNativeDeviceTargetDisplay(ctx, adapter, tv); !errors.Is(err, errDeviceTargetDisplayReaderUnsupported) {
		if err == nil {
			if display.Width != action.Width || display.Height != action.Height {
				return ErrDeviceTargetFrame
			}
			return nil
		}
		if errors.Is(err, strategy.ErrWorkspaceDisplayUnready) {
			return ErrDeviceTargetUnavailable
		}
		// Older vendor dumps can omit the focused display fields. Retain the
		// full screen and rotation validation for that compatibility path.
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
	frame, err := readTargetPNG(ctx, adapter, tv)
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
	if key := action.keyCode(); key != "" {
		event.Key = &strategy.KeyEvent{Kind: "press", Key: key}
	} else if action.Kind == "text" {
		event.Text = action.Text
	} else {
		event.Pointer = &strategy.PointerEvent{Kind: action.Kind, X: float64(*action.X), Y: float64(*action.Y)}
		if action.Kind == "swipe" {
			event.Pointer.Button = fmt.Sprintf("%d,%d", *action.EndX, *action.EndY)
			event.Pointer.DurationMS = action.DurationMS
		}
	}
	return event
}

func (action DeviceTargetInput) keyCode() string {
	switch action.Kind {
	case "back":
		return "KEYCODE_BACK"
	case "home":
		return "KEYCODE_HOME"
	case "up":
		return "KEYCODE_DPAD_UP"
	case "down":
		return "KEYCODE_DPAD_DOWN"
	case "left":
		return "KEYCODE_DPAD_LEFT"
	case "right":
		return "KEYCODE_DPAD_RIGHT"
	case "select":
		return "KEYCODE_DPAD_CENTER"
	case "key":
		return action.Key
	default:
		return ""
	}
}
