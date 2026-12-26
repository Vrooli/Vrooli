package livecapture

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	action "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRecordingTransitionWait(t *testing.T) {
	for _, tc := range []struct {
		name           string
		delta          time.Duration
		input, missing bool
		duration       int32
	}{
		{name: "selector after click", input: true},
		{name: "two second boundary", delta: 2 * time.Second},
		{name: "proportional duration", delta: 3 * time.Second, duration: 1500},
		{name: "long pause capped", delta: 20 * time.Second, duration: 5000},
		{name: "unknown start time", missing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC)
			first := &timeline.TimelineEntry{Action: &action.ActionDefinition{Type: action.ActionType_ACTION_TYPE_CLICK, Params: &action.ActionDefinition_Click{Click: &action.ClickParams{Selector: "#open"}}}}
			if !tc.missing {
				first.Timestamp = timestamppb.New(start)
			}
			second := &timeline.TimelineEntry{Timestamp: timestamppb.New(start.Add(tc.delta)), Action: &action.ActionDefinition{Type: action.ActionType_ACTION_TYPE_WAIT, Params: &action.ActionDefinition_Wait{Wait: &action.WaitParams{WaitFor: &action.WaitParams_DurationMs{DurationMs: 100}}}}}
			if tc.input {
				second.Action = &action.ActionDefinition{Type: action.ActionType_ACTION_TYPE_INPUT, Params: &action.ActionDefinition_Input{Input: &action.InputParams{Selector: "#field", Value: "typed"}}}
			}
			replay, err := generateWorkflowFromTimelineEntries([]*timeline.TimelineEntry{first, second}, nil)
			require.NoError(t, err)
			if !tc.input && tc.duration == 0 {

				require.Len(t, replay.Nodes, 2)
				return
			}

			require.Len(t, replay.Nodes, 3)
			wait := replay.Nodes[1].Action.GetWait()

			if tc.input {
				require.Equal(t, "#field", wait.GetSelector())
				require.Equal(t, action.WaitState_WAIT_STATE_VISIBLE, wait.GetState())
				require.Equal(t, int32(10000), wait.GetTimeoutMs())
			} else {
				require.Equal(t, tc.duration, wait.GetDurationMs())
			}
		})
	}
}

func TestRecordingTransitionRejectsMissingOrMismatchedPayload(t *testing.T) {
	for _, def := range []*action.ActionDefinition{nil, {Type: action.ActionType_ACTION_TYPE_CLICK, Params: &action.ActionDefinition_Wait{Wait: &action.WaitParams{}}}} {
		got, err := generateWorkflowFromTimelineEntries([]*timeline.TimelineEntry{{Action: def}}, nil)
		require.Error(t, err)
		require.Nil(t, got)
	}
}
