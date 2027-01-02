package telemetry

import (
	"maps"

	"github.com/vrooli/api-core/surfaceactivity"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
)

// ObserveContact assigns per-click observation to the current viewer. The
// agent may submit other metadata, but cannot enable the observer itself.
func ObserveContact(instruction *contracts.CompiledInstruction, watching bool) {
	const key = "observe_contact"
	click := watching && instruction.Action.GetClick() != nil
	_, forged := instruction.Metadata[key]
	if !click && !forged {
		return
	}
	hints := maps.Clone(instruction.Metadata)
	delete(hints, key)
	if click {
		if hints == nil {
			hints = make(map[string]string, 1)
		}
		hints[key] = "true"
	}
	instruction.Metadata = hints
}

// AgentEvent projects a successful browser action into an observer cue.
// Geometry comes from the provider's receipt, never a requested selector or
// an animated trajectory. Nothing from the DOM or typed value is copied.
func AgentEvent(action *contracts.ActionDefinition, result contracts.StepOutcome) (surfaceactivity.Event, bool) {
	var event surfaceactivity.Event
	if !result.Success || action == nil || action.GetInput().GetIsSensitive() {
		return event, false
	}
	switch action.GetType() {
	case actions.ActionType_ACTION_TYPE_CLICK:
		event.Kind = surfaceactivity.Click
	case actions.ActionType_ACTION_TYPE_HOVER:
		event.Kind = surfaceactivity.Move
	case actions.ActionType_ACTION_TYPE_FOCUS, actions.ActionType_ACTION_TYPE_SELECT:
		event.Kind = surfaceactivity.Focus
	case actions.ActionType_ACTION_TYPE_BLUR:
		return surfaceactivity.Event{Kind: surfaceactivity.Clear}, true
	case actions.ActionType_ACTION_TYPE_INPUT:
		return surfaceactivity.Event{Kind: surfaceactivity.Typing}, true
	case actions.ActionType_ACTION_TYPE_SCROLL:
		return surfaceactivity.Event{Kind: surfaceactivity.Scroll}, true
	case actions.ActionType_ACTION_TYPE_KEYBOARD, actions.ActionType_ACTION_TYPE_SHORTCUT:
		return surfaceactivity.Event{Kind: surfaceactivity.Key}, true
	case actions.ActionType_ACTION_TYPE_NAVIGATE, actions.ActionType_ACTION_TYPE_TAB_SWITCH:
		return surfaceactivity.Event{Kind: surfaceactivity.Navigate}, true
	default:
		return event, false
	}

	if p := result.ClickPosition; p != nil {
		event.At = surfaceactivity.Pixel(p.X, p.Y)
	} else if b := result.ElementBoundingBox; b != nil && result.SelectorMatchCount <= 1 &&
		b.Width > 0 && b.Height > 0 {
		event.At = surfaceactivity.Pixel(b.X+b.Width/2, b.Y+b.Height/2)
	}
	return event, true
}
