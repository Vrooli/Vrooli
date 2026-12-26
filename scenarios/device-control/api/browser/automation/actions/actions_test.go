package actions

import (
	"testing"

	"github.com/stretchr/testify/require"
	action "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
)

func TestRecordingTransitionSemantics(t *testing.T) {
	for _, tc := range []struct {
		kind         action.ActionType
		wait, change bool
	}{
		{action.ActionType_ACTION_TYPE_NAVIGATE, false, true},
		{action.ActionType_ACTION_TYPE_CLICK, true, true},
		{action.ActionType_ACTION_TYPE_HOVER, true, false},
		{action.ActionType_ACTION_TYPE_DRAG_DROP, true, true},
		{action.ActionType_ACTION_TYPE_SCROLL, true, false},
		{action.ActionType_ACTION_TYPE_GESTURE, true, false},
		{action.ActionType_ACTION_TYPE_INPUT, true, true},
		{action.ActionType_ACTION_TYPE_KEYBOARD, false, true},
		{action.ActionType_ACTION_TYPE_SHORTCUT, false, true},
		{action.ActionType_ACTION_TYPE_FOCUS, true, false},
		{action.ActionType_ACTION_TYPE_BLUR, true, false},
		{action.ActionType_ACTION_TYPE_SELECT, true, true},
		{action.ActionType_ACTION_TYPE_UPLOAD_FILE, true, true},
		{action.ActionType_ACTION_TYPE_WAIT, false, false},
		{action.ActionType_ACTION_TYPE_ASSERT, true, false},
		{action.ActionType_ACTION_TYPE_SCREENSHOT, false, false},
		{action.ActionType_ACTION_TYPE_EXTRACT, true, false},
		{action.ActionType_ACTION_TYPE_EVALUATE, false, true},
		{action.ActionType_ACTION_TYPE_SET_VARIABLE, false, false},
		{action.ActionType_ACTION_TYPE_CONDITIONAL, false, false},
		{action.ActionType_ACTION_TYPE_LOOP, false, false},
		{action.ActionType_ACTION_TYPE_SUBFLOW, false, true},
		{action.ActionType(9999), false, false},
	} {
		t.Run(tc.kind.String(), func(t *testing.T) {
			require.Equal(t, tc.wait, NeedsSelectorWait(tc.kind))
			require.Equal(t, tc.change, TriggersDOMChanges(tc.kind))
		})
	}
}
