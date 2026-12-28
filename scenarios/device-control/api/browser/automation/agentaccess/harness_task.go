package agentaccess

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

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

// The execution loop is shared by Connect and the compact browser tools. Callers validate
// the complete plan before dispatch. Each step re-enters Act so a takeover,
// cancellation or origin change takes effect before the next input.
type PlanStep struct {
	Index   int    `json:"index"`
	Success bool   `json:"success"`
	Kind    string `json:"kind,omitempty"`
	Failure string `json:"failure,omitempty"`
	Elapsed int64  `json:"elapsed_us"`
}

// Aggregate managed-session stage durations once per plan. Elapsed step
// time also includes locking, trace redaction and dispatch overhead.
type PlanTiming struct {
	Profile  int64 `json:"profile_us"`
	Session  int64 `json:"session_us"`
	Evidence int64 `json:"evidence_us"`
}
type PlanResult struct {
	Timing           *PlanTiming `json:"timing,omitempty"`
	EvidenceWarnings int         `json:"evidence_warnings,omitempty"`
	Completed        bool        `json:"completed"`
	Steps            []PlanStep  `json:"steps"`
}

func RunPlan(ctx context.Context, session string, plan []ActRequest, act func(context.Context, string, ActRequest) (ActionResult, error)) PlanResult {
	var result PlanResult
	if len(plan) == 0 || len(plan) > 25 {
		return result
	}
	for _, step := range plan {
		if ctx.Err() != nil {
			return result
		}
		start := time.Now()
		out, err := act(ctx, session, step)
		if out.sessionTime > 0 {
			if result.Timing == nil {
				result.Timing = &PlanTiming{}
			}
			result.Timing.Profile += out.profileTime.Microseconds()
			result.Timing.Session += out.sessionTime.Microseconds()
			result.Timing.Evidence += out.evidenceTime.Microseconds()
		}
		if out.EvidenceWarning != "" {
			result.EvidenceWarnings++
		}
		item := PlanStep{Index: step.Instruction.Index, Elapsed: time.Since(start).Microseconds(), Kind: out.Outcome.StepType, Success: err == nil && out.Outcome.Success}
		if err != nil {
			item.Failure = "action_denied"
			if errors.Is(err, ErrBrowserActionFailed) {
				item.Failure = "action_failed"
			}
		} else if !item.Success {
			item.Failure = "action_failed"
			if f := out.Outcome.Failure; f != nil && f.Kind != "" {
				item.Failure = string(f.Kind)
			}
		}
		result.Steps = append(result.Steps, item)
		if !item.Success {
			return result
		}
	}
	result.Completed = true
	return result
}

func (h *HTTPHandler) runHarnessSequence(w http.ResponseWriter, r *http.Request) {
	var batch browserinteraction.Sequence
	if !decodeJSON(w, r, &batch) {
		return
	}
	if err := batch.Validate(); err != nil {
		writeErrorStatus(w, 400, err)
		return
	}
	plan := make([]ActRequest, len(batch.Steps))
	for i, task := range batch.Steps {
		instruction, target, err := harnessTaskInstruction(task)
		if err != nil {
			writeErrorStatus(w, 400, fmt.Errorf("step %d: %w", i+1, err))
			return
		}
		instruction.Index = i
		plan[i] = ActRequest{Instruction: instruction, TargetURL: target}
	}
	writeResponse(w, RunPlan(r.Context(), chi.URLParam(r, "sessionID"), plan, h.Broker.Act), nil)
}
