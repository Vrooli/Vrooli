package control

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
)

const (
	maxDesktopTextRunes    = 512
	maxDesktopSwipeMS      = 5000
	maxDesktopScrollTicks  = 20
	maxDesktopKeyLength    = 96
	maxDesktopModifierKeys = 4
)

// DesktopInput is one typed event for the local human desktop surface. It
// keeps desktop ergonomics (text, buttons, drag, scroll, chords) out of the
// mobile/Android DeviceTargetInput contract.
type DesktopInput struct {
	Kind            string
	Key             string
	Text            string
	X, Y            *int
	EndX, EndY      *int
	Width, Height   int
	DurationMS      int
	Button          string
	HorizontalTicks int
	VerticalTicks   int
}

var desktopModifierAliases = map[string]string{
	"CTRL": "CTRL", "CONTROL": "CTRL", "CTRLLEFT": "CTRLLEFT", "CONTROLLEFT": "CONTROLLEFT",
	"CTRLRIGHT": "CTRLRIGHT", "CONTROLRIGHT": "CONTROLRIGHT",
	"SHIFT": "SHIFT", "SHIFTLEFT": "SHIFTLEFT", "SHIFTRIGHT": "SHIFTRIGHT",
	"ALT": "ALT", "ALTLEFT": "ALTLEFT", "ALTRIGHT": "ALTRIGHT", "OPTION": "ALT",
	"META": "META", "METALEFT": "METALEFT", "METARIGHT": "METARIGHT",
	"SUPER": "SUPER", "COMMAND": "META", "CMD": "META", "WIN": "META",
}

func desktopPointerButton(raw string) (desktopv1.PointerAction_Button, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "primary", "left":
		return desktopv1.PointerAction_BUTTON_PRIMARY, true
	case "secondary", "right":
		return desktopv1.PointerAction_BUTTON_SECONDARY, true
	case "middle":
		return desktopv1.PointerAction_BUTTON_MIDDLE, true
	default:
		return desktopv1.PointerAction_BUTTON_UNSPECIFIED, false
	}
}

func desktopPointerAction(kind desktopv1.PointerAction_Kind, x, y int, button desktopv1.PointerAction_Button) *desktopv1.Action {
	return &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{
		Kind: kind, DisplayId: "", X: float64(x), Y: float64(y), Button: button,
	}}}
}

func desktopKeyAction(kind desktopv1.KeyAction_Kind, key string) *desktopv1.Action {
	return &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: kind, Key: key}}}
}

func desktopKeyActions(key string) ([]*desktopv1.Action, error) {
	text := strings.TrimSpace(key)
	if text == "" || len(text) > maxDesktopKeyLength {
		return nil, ErrDeviceTargetInput
	}
	if !strings.Contains(text, "+") {
		return []*desktopv1.Action{desktopKeyAction(desktopv1.KeyAction_KIND_PRESS, text)}, nil
	}
	parts := strings.Split(text, "+")
	if len(parts) < 2 || len(parts) > maxDesktopModifierKeys+1 {
		return nil, ErrDeviceTargetInput
	}
	target := strings.TrimSpace(parts[len(parts)-1])
	if target == "" {
		return nil, ErrDeviceTargetInput
	}
	modifiers := make([]string, 0, len(parts)-1)
	for _, raw := range parts[:len(parts)-1] {
		name := strings.ToUpper(strings.TrimSpace(raw))
		normalized, ok := desktopModifierAliases[name]
		if !ok {
			return nil, ErrDeviceTargetInput
		}
		modifiers = append(modifiers, normalized)
	}
	actions := make([]*desktopv1.Action, 0, len(modifiers)*2+1)
	for _, modifier := range modifiers {
		actions = append(actions, desktopKeyAction(desktopv1.KeyAction_KIND_DOWN, modifier))
	}
	actions = append(actions, desktopKeyAction(desktopv1.KeyAction_KIND_PRESS, target))
	for index := len(modifiers) - 1; index >= 0; index-- {
		actions = append(actions, desktopKeyAction(desktopv1.KeyAction_KIND_UP, modifiers[index]))
	}
	return actions, nil
}

func desktopTextActions(text string) ([]*desktopv1.Action, error) {
	if text == "" || utf8.RuneCountInString(text) > maxDesktopTextRunes {
		return nil, ErrDeviceTargetInput
	}
	actions := make([]*desktopv1.Action, 0, utf8.RuneCountInString(text))
	for _, value := range text {
		switch {
		case value == '\n' || value == '\r':
			actions = append(actions, desktopKeyAction(desktopv1.KeyAction_KIND_PRESS, "Enter"))
		case value == '\t':
			actions = append(actions, desktopKeyAction(desktopv1.KeyAction_KIND_PRESS, "Tab"))
		case unicode.IsPrint(value):
			actions = append(actions, desktopKeyAction(desktopv1.KeyAction_KIND_PRESS, string(value)))
		default:
			return nil, ErrDeviceTargetInput
		}
	}
	return actions, nil
}

func (frame desktopFrame) pointerTarget(input DesktopInput) (int, int, desktopv1.PointerAction_Button, error) {
	if input.Width <= 0 || input.Height <= 0 || input.Width != frame.width || input.Height != frame.height ||
		input.X == nil || input.Y == nil || *input.X < 0 || *input.Y < 0 || *input.X >= frame.width || *input.Y >= frame.height {
		return 0, 0, desktopv1.PointerAction_BUTTON_UNSPECIFIED, ErrDeviceTargetFrame
	}
	button, ok := desktopPointerButton(input.Button)
	if !ok {
		return 0, 0, desktopv1.PointerAction_BUTTON_UNSPECIFIED, ErrDeviceTargetInput
	}
	return *input.X, *input.Y, button, nil
}

func (frame desktopFrame) actions(input DesktopInput) ([]*desktopv1.Action, error) {
	if input.Key != "" {
		return desktopKeyActions(input.Key)
	}
	switch input.Kind {
	case "tap":
		if input.Text != "" || input.EndX != nil || input.EndY != nil || input.DurationMS != 0 ||
			input.HorizontalTicks != 0 || input.VerticalTicks != 0 {
			return nil, ErrDeviceTargetInput
		}
		x, y, button, err := frame.pointerTarget(input)
		if err != nil {
			return nil, err
		}
		action := desktopPointerAction(desktopv1.PointerAction_KIND_CLICK, x, y, button)
		action.GetPointer().DisplayId = frame.display
		return []*desktopv1.Action{action}, nil
	case "double_tap":
		if input.Text != "" || input.EndX != nil || input.EndY != nil || input.DurationMS != 0 ||
			input.HorizontalTicks != 0 || input.VerticalTicks != 0 {
			return nil, ErrDeviceTargetInput
		}
		x, y, button, err := frame.pointerTarget(input)
		if err != nil {
			return nil, err
		}
		action := desktopPointerAction(desktopv1.PointerAction_KIND_CLICK, x, y, button)
		action.GetPointer().DisplayId = frame.display
		second := desktopPointerAction(desktopv1.PointerAction_KIND_CLICK, x, y, button)
		second.GetPointer().DisplayId = frame.display
		return []*desktopv1.Action{action, second}, nil
	case "swipe":
		if input.Text != "" || input.HorizontalTicks != 0 || input.VerticalTicks != 0 ||
			input.DurationMS < 0 || input.DurationMS > maxDesktopSwipeMS {
			return nil, ErrDeviceTargetInput
		}
		x, y, button, err := frame.pointerTarget(input)
		if err != nil {
			return nil, err
		}
		if input.EndX == nil || input.EndY == nil || *input.EndX < 0 || *input.EndY < 0 ||
			*input.EndX >= frame.width || *input.EndY >= frame.height {
			return nil, ErrDeviceTargetFrame
		}
		down := desktopPointerAction(desktopv1.PointerAction_KIND_DOWN, x, y, button)
		down.GetPointer().DisplayId = frame.display
		move := desktopPointerAction(desktopv1.PointerAction_KIND_MOVE, *input.EndX, *input.EndY, desktopv1.PointerAction_BUTTON_UNSPECIFIED)
		move.GetPointer().DisplayId = frame.display
		up := desktopPointerAction(desktopv1.PointerAction_KIND_UP, *input.EndX, *input.EndY, button)
		up.GetPointer().DisplayId = frame.display
		return []*desktopv1.Action{down, move, up}, nil
	case "scroll":
		if input.Text != "" || input.EndX != nil || input.EndY != nil || input.DurationMS != 0 || input.Button != "" ||
			input.HorizontalTicks < -maxDesktopScrollTicks || input.HorizontalTicks > maxDesktopScrollTicks ||
			input.VerticalTicks < -maxDesktopScrollTicks || input.VerticalTicks > maxDesktopScrollTicks ||
			(input.HorizontalTicks == 0 && input.VerticalTicks == 0) {
			return nil, ErrDeviceTargetInput
		}
		x, y, _, err := frame.pointerTarget(input)
		if err != nil {
			return nil, err
		}
		return []*desktopv1.Action{{Action: &desktopv1.Action_Wheel{Wheel: &desktopv1.WheelAction{
			DisplayId: frame.display, X: float64(x), Y: float64(y),
			HorizontalTicks: int32(input.HorizontalTicks), VerticalTicks: int32(input.VerticalTicks),
		}}}}, nil
	case "text":
		if input.X != nil || input.Y != nil || input.EndX != nil || input.EndY != nil || input.Width != 0 || input.Height != 0 ||
			input.DurationMS != 0 || input.Button != "" || input.HorizontalTicks != 0 || input.VerticalTicks != 0 {
			return nil, ErrDeviceTargetInput
		}
		return desktopTextActions(input.Text)
	default:
		return nil, ErrDeviceTargetInput
	}
}

// Event applies one typed desktop event under the human control lease. Multi-step
// gestures release held modifiers/buttons on failure through the deferred key-up.
func (d *DesktopViewer) Event(ctx context.Context, token, revision string, input DesktopInput) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.validLocked(token) || d.confirming {
		return ErrDeviceTargetLease
	}
	if revision == "" || revision != d.frame.revision {
		return ErrDeviceTargetFrame
	}
	actions, err := d.frame.actions(input)
	if err != nil {
		return err
	}
	if len(actions) == 0 {
		return ErrDeviceTargetInput
	}
	geometry := d.frame.geometry
	applied := 0
	defer func() {
		if applied == 0 || applied == len(actions) {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		for index := applied - 1; index >= 0; index-- {
			if down := actions[index].GetKey(); down != nil && down.Kind == desktopv1.KeyAction_KIND_DOWN {
				_ = d.stream.act(cleanup, uuid.NewString(), &desktopv1.Action{Action: &desktopv1.Action_Key{
					Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_UP, Key: down.Key},
				}}, geometry)
			}
		}
		// Release a pointer held by a drag whose later step failed. Use the
		// last applied pointer position so the up lands where the compositor saw it.
		var lastPointer *desktopv1.PointerAction
		for index := applied - 1; index >= 0; index-- {
			if pointer := actions[index].GetPointer(); pointer != nil {
				lastPointer = pointer
				break
			}
		}
		if lastPointer != nil {
			for index := applied - 1; index >= 0; index-- {
				pointer := actions[index].GetPointer()
				if pointer != nil && pointer.Kind == desktopv1.PointerAction_KIND_DOWN {
					_ = d.stream.act(cleanup, uuid.NewString(), &desktopv1.Action{Action: &desktopv1.Action_Pointer{
						Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_UP, DisplayId: pointer.DisplayId, X: lastPointer.X, Y: lastPointer.Y, Button: pointer.Button},
					}}, geometry)
					break
				}
			}
		}
	}()
	for index, action := range actions {
		if err := d.stream.act(ctx, uuid.NewString(), action, geometry); err != nil {
			d.frame = desktopFrame{}
			return err
		}
		applied = index + 1
		if index == 0 && input.Kind == "double_tap" {
			time.Sleep(40 * time.Millisecond)
		}
	}
	return nil
}
