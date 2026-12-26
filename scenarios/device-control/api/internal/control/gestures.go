package control

import (
	"fmt"
	"math"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func pixelStep(step Step) bool {
	space, _ := step.Arguments["coordinate_space"].(string)
	return strings.EqualFold(space, "pixel")
}

// A partial or invalid pair must never turn a guarded replay into unrestricted input.
func recordedFrame(step Step) (int, int, error) {
	w, hasWidth := step.Arguments["width"]
	h, hasHeight := step.Arguments["height"]
	if !hasWidth && !hasHeight {
		return 0, 0, nil
	}
	width, wok := number(w)
	height, hok := number(h)
	if !wok || !hok || width <= 0 || height <= 0 || width > deviceTargetPixelLimit || height > deviceTargetPixelLimit || width != math.Trunc(width) || height != math.Trunc(height) || int(width) > deviceTargetPixelLimit/int(height) {
		return 0, 0, fmt.Errorf("step %s requires both positive, bounded frame dimensions", step.ID)
	}
	return int(width), int(height), nil
}

func gesturePoint(step Step, prefix string) (float64, float64, error) {
	x, xok := number(step.Arguments[prefix+"x"])
	y, yok := number(step.Arguments[prefix+"y"])
	if !xok || !yok || !(x >= 0 && x <= 1 && y >= 0 && y <= 1) {
		return 0, 0, fmt.Errorf("gesture %s requires normalized %s coordinates", step.ID, prefix)
	}
	return x, y, nil
}

// inputEvent is pure. Preflight and dispatch use identical geometry, key,
// text and direction rules, including the guard on recorded Android frames.
// A double tap is two explicit presses and never a retry.
func inputEvent(step Step) (strategy.Actuation, error) {
	var event strategy.Actuation
	p := strategy.PointerEvent{Kind: step.Kind, Normalized: true}
	var err error
	switch step.Kind {
	case "key":
		if strings.TrimSpace(step.Target) == "" {
			return event, fmt.Errorf("a key name is required")
		}
		event.Key = &strategy.KeyEvent{Kind: "press", Key: step.Target}
		return event, nil
	case "text":
		if step.Target == "" {
			return event, fmt.Errorf("text is required")
		}
		event.Text = step.Target
		return event, nil
	case "scroll-to":
		direction, _ := step.Arguments["direction"].(string)
		if direction != "" && direction != "up" && direction != "down" {
			return event, fmt.Errorf("scroll direction must be up or down")
		}
		event.Action, event.Value, event.Direction = step.Kind, step.Target, direction
		return event, nil
	case "tap":
		p.Normalized = !pixelStep(step)
		p.X, p.Y, err = coordinates(step)
		if err == nil && (!(p.X >= 0 && p.Y >= 0 && p.X <= deviceTargetPixelLimit && p.Y <= deviceTargetPixelLimit) || p.Normalized && (p.X > 1 || p.Y > 1)) {
			return event, fmt.Errorf("tap coordinates outside the selected space")
		}
	case "long-press", "double-tap":
		p.X, p.Y, err = gesturePoint(step, "")
		if step.Kind == "double-tap" {
			p.Kind = "tap"
		} else {
			p.DurationMS = 800
		}
	case "swipe", "drag", "fling":
		p.X, p.Y, err = gesturePoint(step, "start_")
		if err == nil {
			x, y, e := gesturePoint(step, "end_")
			if e != nil {
				return event, e
			}
			p.Button = fmt.Sprintf("%f,%f", x, y)
		}
		p.DurationMS = 300
	default:
		return event, fmt.Errorf("unsupported input step %q", step.Kind)
	}
	if err != nil {
		return event, err
	}
	if raw, provided := step.Arguments["duration_ms"]; provided && p.DurationMS != 0 {
		duration, ok := number(raw)
		if !ok || duration != math.Trunc(duration) || !(duration > 0 && duration <= float64(maxStepTimeoutMS)) {
			return event, fmt.Errorf("invalid gesture duration_ms")
		}
		p.DurationMS = int(duration)
	}
	p.Width, p.Height, err = recordedFrame(step)
	if err != nil {
		return event, err
	}
	if !p.Normalized && p.Width != 0 && (p.X >= float64(p.Width) || p.Y >= float64(p.Height)) {
		return event, fmt.Errorf("tap coordinates exceed recorded frame")
	}
	event.Pointer = &p
	return event, nil
}
