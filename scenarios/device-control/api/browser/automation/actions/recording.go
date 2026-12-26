package actions

import (
	"fmt"
	"slices"
	"time"

	action "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
)

// NextClickOrdinal compares two observations from the same recording target.
// The caller proves the recording, page and frame identity and starts at 1.
// Browser event.detail increments for a double or triple click. Dispatching
// each ordinal as a new action would produce three or six clicks instead.
func NextClickOrdinal(a, b *action.ClickParams, from, to time.Time) bool {
	return !from.IsZero() && !to.Before(from) && to.Sub(from) <= 1500*time.Millisecond &&
		a.GetClickCount() >= 1 && a.GetClickCount() < 3 && b.GetClickCount() == a.GetClickCount()+1 &&
		a.GetSelector() != "" && a.GetSelector() == b.GetSelector() &&
		a.GetButton() == b.GetButton() && slices.Equal(a.GetModifiers(), b.GetModifiers()) &&
		a.GetDelayMs() == b.GetDelayMs() && a.GetForce() == b.GetForce() && a.GetScrollIntoView() == b.GetScrollIntoView()
}

// SetRecordedGestureTrace names the kind of contact on a compiled copy.
// Keep the metric dimension bounded and independent of page and user data.
func SetRecordedGestureTrace(g *action.GestureParams) {
	if g == nil || g.GetTraceLabel() != "" {
		return
	}
	var label string
	switch g.GestureType {
	case action.GestureType_GESTURE_TYPE_SWIPE:
		label = "swipe"
	case action.GestureType_GESTURE_TYPE_LONG_PRESS:
		label = "long-press"
	case action.GestureType_GESTURE_TYPE_DOUBLE_TAP:
		label = "double-tap"
	default:
		return
	}
	g.TraceLabel = &label
}

// NeedsSelectorWait identifies recorded steps which benefit from waiting for a visible target.
func NeedsSelectorWait(kind action.ActionType) bool {
	switch kind {
	case action.ActionType_ACTION_TYPE_CLICK,
		action.ActionType_ACTION_TYPE_HOVER,
		action.ActionType_ACTION_TYPE_DRAG_DROP,
		action.ActionType_ACTION_TYPE_SCROLL,
		action.ActionType_ACTION_TYPE_GESTURE,
		action.ActionType_ACTION_TYPE_INPUT,
		action.ActionType_ACTION_TYPE_FOCUS,
		action.ActionType_ACTION_TYPE_BLUR,
		action.ActionType_ACTION_TYPE_SELECT,
		action.ActionType_ACTION_TYPE_UPLOAD_FILE,
		action.ActionType_ACTION_TYPE_ASSERT,
		action.ActionType_ACTION_TYPE_EXTRACT:
		return true
	}
	return false
}

// TriggersDOMChanges identifies actions that can change the next recorded target.
func TriggersDOMChanges(kind action.ActionType) bool {
	switch kind {
	case action.ActionType_ACTION_TYPE_NAVIGATE,
		action.ActionType_ACTION_TYPE_CLICK,
		action.ActionType_ACTION_TYPE_DRAG_DROP,
		action.ActionType_ACTION_TYPE_INPUT,
		action.ActionType_ACTION_TYPE_KEYBOARD,
		action.ActionType_ACTION_TYPE_SHORTCUT,
		action.ActionType_ACTION_TYPE_SELECT,
		action.ActionType_ACTION_TYPE_UPLOAD_FILE,
		action.ActionType_ACTION_TYPE_EVALUATE,
		action.ActionType_ACTION_TYPE_SUBFLOW:
		return true
	}
	return false
}

// RecordingTargets validates the recordable subset and exposes its selector
// fields to the privacy filter and compiler. A nil target is absent by design.
// A present but empty target cannot safely default to the page or active field.
func RecordingTargets(def *action.ActionDefinition) (primary, secondary *string, err error) {
	if err := ValidateDefinition(def); err != nil {
		return nil, nil, err
	}
	switch p := def.GetParams().(type) {
	case *action.ActionDefinition_Click:
		primary = &p.Click.Selector
	case *action.ActionDefinition_Input:
		primary = &p.Input.Selector
	case *action.ActionDefinition_Hover:
		primary = &p.Hover.Selector
	case *action.ActionDefinition_Focus:
		primary = &p.Focus.Selector
	case *action.ActionDefinition_Blur:
		primary = p.Blur.Selector
	case *action.ActionDefinition_SelectOption:
		primary = &p.SelectOption.Selector
	case *action.ActionDefinition_Assert:
		primary = &p.Assert.Selector
	case *action.ActionDefinition_Scroll:
		primary = p.Scroll.Selector
	case *action.ActionDefinition_DragDrop:
		primary, secondary = &p.DragDrop.SourceSelector, p.DragDrop.TargetSelector
	case *action.ActionDefinition_Gesture:
		primary = p.Gesture.Selector
	case *action.ActionDefinition_Screenshot:
		primary = p.Screenshot.Selector
	case *action.ActionDefinition_Navigate:
		secondary = p.Navigate.WaitForSelector
	case *action.ActionDefinition_Wait:
		if target, ok := p.Wait.GetWaitFor().(*action.WaitParams_Selector); ok {
			primary = &target.Selector
		}
	case *action.ActionDefinition_Keyboard:
	default:
		return nil, nil, fmt.Errorf("unsupported recorded action type %s", def.GetType())
	}
	return primary, secondary, nil
}
