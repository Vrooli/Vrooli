package livecapture

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	a "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func observedClick(n int32) *timeline.TimelineEntry {
	return &timeline.TimelineEntry{
		SequenceNum: n, Timestamp: timestamppb.New(time.Unix(100, 0).Add(time.Duration(n) * 1500 * time.Millisecond)),
		Context:   &base.EventContext{Origin: &base.EventContext_SessionId{SessionId: "recorded"}, Source: base.RecordingSource_RECORDING_SOURCE_AUTO.Enum()},
		Telemetry: &domain.ActionTelemetry{Url: "https://example.invalid/board", DriverPageId: proto.String("page"), FrameId: proto.String("frame"), FramePath: []string{"#card"}},
		Action:    &a.ActionDefinition{Type: a.ActionType_ACTION_TYPE_CLICK, Params: &a.ActionDefinition_Click{Click: &a.ClickParams{Selector: "#select", ClickCount: proto.Int32(n), Button: a.MouseButton_MOUSE_BUTTON_LEFT.Enum()}}},
	}
}

func compiledClicks(t *testing.T, entries ...*timeline.TimelineEntry) []int32 {
	t.Helper()
	flow, err := generateWorkflowFromTimelineEntries(entries, nil)
	require.NoError(t, err)
	var counts []int32
	for _, node := range flow.Nodes {
		if c := node.Action.GetClick(); c != nil {
			counts = append(counts, c.GetClickCount())
		}
	}
	return counts
}

func TestRecordedClickOrdinalsPreserveHistory(t *testing.T) {
	first, second, third := observedClick(1), observedClick(2), observedClick(3)
	require.Equal(t, []int32{2}, compiledClicks(t, first, second))
	require.Equal(t, []int32{3}, compiledClicks(t, first, second, third))
	require.Equal(t, []int32{2, 3}, compiledClicks(t, second, third))
	require.Equal(t, []int32{1, 3}, compiledClicks(t, first, third))
	require.Equal(t, []int32{1, 1}, compiledClicks(t, first, first))
	require.Equal(t, []int32{1, 2}, compiledClicks(t, first, nil, second))
	flow, err := generateWorkflowFromTimelineEntries([]*timeline.TimelineEntry{first, second, third}, nil)
	require.NoError(t, err)
	require.Len(t, flow.Nodes, 2)
	require.Equal(t, "#card", flow.Nodes[0].Action.GetFrameSwitch().GetSelector())
	flow.Nodes[1].Action.GetClick().Selector = "changed"
	for _, i := range []*timeline.TimelineEntry{first, second, third} {
		require.True(t, proto.Equal(observedClick(i.SequenceNum), i))
	}
}
func TestRecordedClickContextBoundaries(t *testing.T) {
	for name, change := range map[string]func(*timeline.TimelineEntry){
		"manual": func(e *timeline.TimelineEntry) {
			e.Context.Source = base.RecordingSource_RECORDING_SOURCE_MANUAL.Enum()
		},
		"not observed": func(e *timeline.TimelineEntry) { e.Context.Source = nil },
		"confirmation": func(e *timeline.TimelineEntry) { e.Context.NeedsConfirmation = proto.Bool(true) },
		"session":      func(e *timeline.TimelineEntry) { e.Context.Origin = &base.EventContext_SessionId{SessionId: "other"} },
		"url":          func(e *timeline.TimelineEntry) { e.Telemetry.Url += "/other" },
		"frameID":      func(e *timeline.TimelineEntry) { e.Telemetry.FrameId = proto.String("other") },
		"framePath":    func(e *timeline.TimelineEntry) { e.Telemetry.FramePath = []string{"#other"} },
		"selector":     func(e *timeline.TimelineEntry) { e.Action.GetClick().Selector = "#other" },
		"button":       func(e *timeline.TimelineEntry) { e.Action.GetClick().Button = a.MouseButton_MOUSE_BUTTON_RIGHT.Enum() },
		"modifiers": func(e *timeline.TimelineEntry) {
			e.Action.GetClick().Modifiers = []a.KeyboardModifier{a.KeyboardModifier_KEYBOARD_MODIFIER_SHIFT}
		},
		"missing time": func(e *timeline.TimelineEntry) { e.Timestamp = nil },
		"reverse time": func(e *timeline.TimelineEntry) { e.Timestamp.Seconds -= 2 },
		"late":         func(e *timeline.TimelineEntry) { e.Timestamp.Nanos++ },
		"gap":          func(e *timeline.TimelineEntry) { e.SequenceNum++ },
	} {
		t.Run(name, func(t *testing.T) {
			first, second := observedClick(1), observedClick(2)
			change(second)
			require.Equal(t, []int32{1, 2}, compiledClicks(t, first, second))
		})
	}
	// An unbound different page still reports its original target error.
	first, second := observedClick(1), observedClick(2)
	second.Telemetry.DriverPageId = proto.String("other")
	_, err := generateWorkflowFromTimelineEntries([]*timeline.TimelineEntry{first, second}, nil)
	require.ErrorContains(t, err, "not replayable")
}

func TestRecordedDragAndTouchKeepTargets(t *testing.T) {
	first := observedClick(1)
	for _, kind := range []a.GestureType{a.GestureType_GESTURE_TYPE_SWIPE, a.GestureType_GESTURE_TYPE_DOUBLE_TAP, a.GestureType_GESTURE_TYPE_LONG_PRESS} {
		t.Run(kind.String(), func(t *testing.T) {
			drop, gesture := observedClick(2), observedClick(3)
			drop.Action = &a.ActionDefinition{Type: a.ActionType_ACTION_TYPE_DRAG_DROP, Params: &a.ActionDefinition_DragDrop{DragDrop: &a.DragDropParams{
				SourceSelector: "#source", TargetSelector: proto.String("#zone"), TargetOffsetX: proto.Int32(-8), TargetOffsetY: proto.Int32(3),
			}}}
			touch := &a.GestureParams{GestureType: kind, Selector: proto.String("#screen"), DurationMs: proto.Int32(625)}
			if kind == a.GestureType_GESTURE_TYPE_SWIPE {
				touch.Direction = a.SwipeDirection_SWIPE_DIRECTION_DOWN.Enum()
				touch.Distance = proto.Int32(67)
			}
			gesture.Action = &a.ActionDefinition{Type: a.ActionType_ACTION_TYPE_GESTURE, Params: &a.ActionDefinition_Gesture{Gesture: touch}}
			flow, err := generateWorkflowFromTimelineEntries([]*timeline.TimelineEntry{first, drop, gesture}, nil)
			require.NoError(t, err)
			require.Len(t, flow.Nodes, 6)
			require.Equal(t, "#source", flow.Nodes[2].Action.GetWait().GetSelector())
			require.True(t, proto.Equal(drop.Action.GetDragDrop(), flow.Nodes[3].Action.GetDragDrop()))
			require.Equal(t, "#screen", flow.Nodes[4].Action.GetWait().GetSelector())
			saved := proto.CloneOf(flow.Nodes[5].Action.GetGesture())
			require.Contains(t, []string{"swipe", "double-tap", "long-press"}, saved.GetTraceLabel())
			require.Nil(t, touch.TraceLabel)
			saved.TraceLabel = nil
			require.True(t, proto.Equal(touch, saved))
		})
	}
}
