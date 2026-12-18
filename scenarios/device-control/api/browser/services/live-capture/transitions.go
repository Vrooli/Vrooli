package livecapture

import (
	"time"

	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	"google.golang.org/protobuf/proto"
)

func pageIndex(pages []string, target string) int {
	for index, page := range pages {
		if page == target {
			return index
		}
	}
	return -1
}

func tabSwitchAction(action basactions.TabSwitchAction, index int32, url string) *basactions.ActionDefinition {
	params := &basactions.TabSwitchParams{Action: action}
	label := "Switch tab"
	if action == basactions.TabSwitchAction_TAB_SWITCH_ACTION_OPEN {
		label = "Open tab"
		params.Url = proto.String(url)
	} else {
		params.Index = proto.Int32(index)
	}
	return &basactions.ActionDefinition{
		Type:     basactions.ActionType_ACTION_TYPE_TAB_SWITCH,
		Params:   &basactions.ActionDefinition_TabSwitch{TabSwitch: params},
		Metadata: &basactions.ActionMetadata{Label: proto.String(label)},
	}
}

// AppendFramePathTransition keeps recorded targets in their original frames.
func AppendFramePathTransition(appendNode func(*basactions.ActionDefinition), from, to []string) {
	shared := 0
	for shared < len(from) && shared < len(to) && from[shared] == to[shared] {
		shared++
	}
	for index := len(from); index > shared; index-- {
		appendNode(frameSwitchAction(basactions.FrameSwitchAction_FRAME_SWITCH_ACTION_PARENT, ""))
	}
	for _, selector := range to[shared:] {
		appendNode(frameSwitchAction(basactions.FrameSwitchAction_FRAME_SWITCH_ACTION_ENTER, selector))
	}
}

func frameSwitchAction(action basactions.FrameSwitchAction, selector string) *basactions.ActionDefinition {
	label := "Return to parent frame"
	params := &basactions.FrameSwitchParams{Action: action}
	if action == basactions.FrameSwitchAction_FRAME_SWITCH_ACTION_ENTER {
		label = "Enter recorded frame"
		params.Selector = proto.String(selector)
	}
	return &basactions.ActionDefinition{
		Type:   basactions.ActionType_ACTION_TYPE_FRAME_SWITCH,
		Params: &basactions.ActionDefinition_FrameSwitch{FrameSwitch: params},
		Metadata: &basactions.ActionMetadata{
			Label: proto.String(label),
		},
	}
}

// transitionWait emits the typed wait for either a recording or a timeline.
// A missing timestamp is not evidence of an elapsed delay.
func transitionWait(current, next basactions.ActionType, selector string, urlChanged bool, from, to time.Time) *basactions.ActionDefinition {
	var gap int64
	if !from.IsZero() && !to.IsZero() {
		gap = to.Sub(from).Milliseconds()
	}
	var label string
	params := &basactions.WaitParams{}
	switch {
	case selector != "" && actions.NeedsSelectorWait(next) && (actions.TriggersDOMChanges(current) || urlChanged || gap > 500):
		params.TimeoutMs = proto.Int32(10000)
		params.WaitFor = &basactions.WaitParams_Selector{Selector: selector}
		params.State = basactions.WaitState_WAIT_STATE_VISIBLE.Enum()
		label = "Wait for " + selector
	case gap > 2000:
		duration := int32(min(gap/2, 5000))
		params.TimeoutMs = proto.Int32(duration)
		params.WaitFor = &basactions.WaitParams_DurationMs{DurationMs: duration}
		label = "Wait for page to stabilize"
	default:
		return nil
	}
	return &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_WAIT, Params: &basactions.ActionDefinition_Wait{Wait: params}, Metadata: &basactions.ActionMetadata{Label: proto.String(label)}}
}
