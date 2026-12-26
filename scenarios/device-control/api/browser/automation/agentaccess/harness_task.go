package agentaccess

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/browserinteraction"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
)

func (h *HTTPHandler) runHarnessTask(w http.ResponseWriter, r *http.Request) {
	var request browserinteraction.Task
	if !decodeJSON(w, r, &request) {
		return
	}
	result, err := h.Broker.runTask(r.Context(), chi.URLParam(r, "sessionID"), request)
	writeResponse(w, result, err)
}

// runTask is the single dispatch for a direct /task and a borrowed harness tool.
func (b *Broker) runTask(ctx context.Context, sessionID string, request browserinteraction.Task) (any, error) {
	if err := request.Validate(); err != nil {
		return nil, err
	}
	switch request.Operation {
	case "focus_field", "dictate":
		return runFieldTask(ctx, b, sessionID, request)
	case "receipt":
		result, err := b.SettlementReceipt(ctx, sessionID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"settlement_status": result.Status, "receipt": result.Receipt}, nil
	case "observe", "screenshot":
		return b.Observe(ctx, sessionID, ObserveRequest{TestID: request.TestID, WaitUntil: request.WaitUntil, SettleMs: request.SettleMs})
	case "read", "locate":
		return b.AccessibilityTree(ctx, sessionID)
	default:
		instruction, targetURL, err := harnessTaskInstruction(request)
		if err != nil {
			return nil, err
		}
		result, err := b.Act(ctx, sessionID, ActRequest{Instruction: instruction, TargetURL: targetURL})
		if err != nil {
			return nil, err
		}
		result.Outcome = actionReceipt(result.Outcome)
		return result, nil
	}
}

// Observation is explicit. A live input never implicitly collects an image or DOM.
func liveInstruction(action *basactions.ActionDefinition) contracts.CompiledInstruction {
	return contracts.CompiledInstruction{NodeID: uuid.NewString(), Action: action, Telemetry: &execution.StepTelemetryDirective{ReceiptOnly: true}}
}

// Both traces and live tools publish only execution metadata, including when
// a third-party provider returns a richer outcome.
func actionReceipt(o contracts.StepOutcome) contracts.StepOutcome {
	return contracts.StepOutcome{SchemaVersion: o.SchemaVersion, PayloadVersion: o.PayloadVersion, StepIndex: o.StepIndex, Attempt: o.Attempt, NodeID: o.NodeID, StepType: o.StepType, Success: o.Success, DurationMs: o.DurationMs}
}

func harnessTaskInstruction(request browserinteraction.Task) (contracts.CompiledInstruction, string, error) {
	selector := request.Selector
	if request.Ref != "" {
		// Only the Broker/driver understand this sentinel. The caller never sends
		// or receives a CSS selector when using an accessibility reference.
		selector = "@bas-ref:" + request.Ref
	}
	var action *basactions.ActionDefinition
	switch request.Operation {
	case "navigate":
		action = &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: request.URL}}}
		return liveInstruction(action), request.URL, nil
	case "click":
		action = &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_CLICK, Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: selector}}}
	case "hover":
		action = &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_HOVER, Params: &basactions.ActionDefinition_Hover{Hover: &basactions.HoverParams{Selector: selector}}}
	case "focus":
		action = &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_FOCUS, Params: &basactions.ActionDefinition_Focus{Focus: &basactions.FocusParams{Selector: selector}}}
	case "fill", "type":
		clearFirst := request.Operation == "fill"
		action = &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_INPUT, Params: &basactions.ActionDefinition_Input{Input: &basactions.InputParams{Selector: selector, Value: request.Value, ClearFirst: &clearFirst}}}
	case "scroll":
		behavior := basactions.ScrollBehavior_SCROLL_BEHAVIOR_AUTO
		x, y, deltaX, deltaY := request.X, request.Y, request.DeltaX, request.DeltaY
		action = &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_SCROLL, Params: &basactions.ActionDefinition_Scroll{Scroll: &basactions.ScrollParams{
			X: &x, Y: &y, DeltaX: &deltaX, DeltaY: &deltaY, Behavior: &behavior,
		}}}
	case "keyboard":
		key := request.Key
		press := basactions.KeyAction_KEY_ACTION_PRESS
		keyboard := &basactions.KeyboardParams{Key: &key, Action: &press}
		if len(request.Modifiers) == 1 {
			switch request.Modifiers[0] {
			case "ctrl":
				keyboard.Modifiers = []basactions.KeyboardModifier{basactions.KeyboardModifier_KEYBOARD_MODIFIER_CTRL}
			case "meta":
				keyboard.Modifiers = []basactions.KeyboardModifier{basactions.KeyboardModifier_KEYBOARD_MODIFIER_META}
			default:
				return contracts.CompiledInstruction{}, "", errors.New("keyboard modifier must be ctrl or meta")
			}
		}
		action = &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_KEYBOARD, Params: &basactions.ActionDefinition_Keyboard{Keyboard: keyboard}}
	default:
		return contracts.CompiledInstruction{}, "", errors.New("operation is not an action")
	}
	return liveInstruction(action), "", nil
}
