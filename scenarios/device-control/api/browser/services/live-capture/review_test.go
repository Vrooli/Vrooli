package livecapture

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	a "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"google.golang.org/protobuf/proto"
)

func TestRecordedReviewNamesPrivateInputsAndKeepsAuthoredClears(t *testing.T) {
	s := &Service{}
	for _, source := range []base.RecordingSource{
		base.RecordingSource_RECORDING_SOURCE_AUTO,
		base.RecordingSource_RECORDING_SOURCE_MANUAL,
		base.RecordingSource_RECORDING_SOURCE_UNSPECIFIED,
	} {
		t.Run(source.String(), func(t *testing.T) {
			e := observedClick(1)
			e.Id = uuid.NewString()
			e.Context.Source = source.Enum()
			e.Telemetry = nil
			e.Action = &a.ActionDefinition{Type: a.ActionType_ACTION_TYPE_INPUT, Params: &a.ActionDefinition_Input{Input: &a.InputParams{Selector: "#field", ClearFirst: proto.Bool(true), Value: "synthetic"}}}
			require.NoError(t, driver.PrepareRecordedEntry(e, "recorded"))
			require.True(t, e.Context.GetNeedsConfirmation())
			require.Empty(t, e.Action.GetInput().Value)
			edit := proto.CloneOf(e)
			edit.Context.NeedsConfirmation = proto.Bool(false)
			edit.SequenceNum = 99
			got, err := s.reviewedEntries(t.Context(), "recorded", []*timeline.TimelineEntry{e}, []*timeline.TimelineEntry{edit})
			require.NoError(t, err)
			require.Equal(t, e.SequenceNum, got[0].SequenceNum)
			require.EqualValues(t, 99, edit.SequenceNum)
			require.True(t, e.Context.GetNeedsConfirmation())
			require.Empty(t, e.Action.GetInput().Value)
			flow, err := generateWorkflowFromTimelineEntries(got, nil)
			require.NoError(t, err)
			require.True(t, actions.HasRecordedInputs(flow))
			require.Equal(t, "{{value_1}}", flow.Nodes[0].Action.GetInput().Value)
			require.True(t, flow.Nodes[0].Action.GetInput().GetClearFirst())
			edit.Action.GetInput().Value = "discard me"
			_, err = s.reviewedEntries(t.Context(), "recorded", []*timeline.TimelineEntry{e}, []*timeline.TimelineEntry{edit})
			require.Error(t, err)
			require.NotContains(t, err.Error(), "discard me")
		})
	}
	for _, authored := range []string{"", "literal test value"} {
		in := &a.InputParams{Selector: "#input", Value: authored, ClearFirst: proto.Bool(true)}
		e := &timeline.TimelineEntry{Context: &base.EventContext{Source: base.RecordingSource_RECORDING_SOURCE_MANUAL.Enum()}, Action: &a.ActionDefinition{Type: a.ActionType_ACTION_TYPE_INPUT, Params: &a.ActionDefinition_Input{Input: in}}}
		flow, err := generateWorkflowFromTimelineEntries([]*timeline.TimelineEntry{e}, nil)
		require.NoError(t, err)
		require.False(t, actions.HasRecordedInputs(flow))
		require.True(t, proto.Equal(in, flow.Nodes[0].Action.GetInput()))
	}
}

func TestRecordedReviewChecksEntryOriginIdentityAndURL(t *testing.T) {
	s := &Service{}
	nav := observedClick(1)
	nav.Id = uuid.NewString()
	nav.Action = &a.ActionDefinition{Type: a.ActionType_ACTION_TYPE_NAVIGATE, Params: &a.ActionDefinition_Navigate{Navigate: &a.NavigateParams{Url: "https://example.invalid/account?state=synthetic"}}}
	require.NoError(t, driver.PrepareRecordedEntry(nav, "recorded"))
	require.True(t, nav.Context.GetNeedsConfirmation())
	require.Equal(t, "https://example.invalid/account", nav.Action.GetNavigate().Url)
	edit := proto.CloneOf(nav)
	edit.Context.NeedsConfirmation = proto.Bool(false)
	edit.Action.GetNavigate().Url = "https://example.invalid/checkout"
	replay, err := s.reviewedEntries(t.Context(), "recorded", []*timeline.TimelineEntry{nav}, []*timeline.TimelineEntry{edit})
	require.NoError(t, err)
	require.True(t, proto.Equal(edit, replay[0]))
	require.True(t, nav.Context.GetNeedsConfirmation())
	for name, change := range map[string]func(*timeline.TimelineEntry){
		"credential":       func(e *timeline.TimelineEntry) { e.Action.GetNavigate().Url = "https://user:pass@example.invalid" },
		"query":            func(e *timeline.TimelineEntry) { e.Action.GetNavigate().Url += "?auth=x" },
		"token":            func(e *timeline.TimelineEntry) { e.Action.GetNavigate().Url += "/reset/token" },
		"origin":           func(e *timeline.TimelineEntry) { e.Context.Origin = &base.EventContext_SessionId{SessionId: "other"} },
		"stale":            func(e *timeline.TimelineEntry) { e.Id = uuid.NewString() },
		"page":             func(e *timeline.TimelineEntry) { e.Telemetry.DriverPageId = proto.String("other") },
		"no ack":           func(e *timeline.TimelineEntry) { e.Context.NeedsConfirmation = nil },
		"different action": func(e *timeline.TimelineEntry) { e.Action = observedClick(1).Action },
	} {
		t.Run(name, func(t *testing.T) {
			bad := proto.CloneOf(edit)
			change(bad)
			_, err := s.reviewedEntries(t.Context(), "recorded", []*timeline.TimelineEntry{nav}, []*timeline.TimelineEntry{bad})
			require.Error(t, err)
		})
	}
	_, err = s.reviewedEntries(t.Context(), "recorded", []*timeline.TimelineEntry{nav}, []*timeline.TimelineEntry{edit, edit})
	require.Error(t, err)
	nav.Context.Source = base.RecordingSource_RECORDING_SOURCE_OBSERVATION.Enum()
	_, err = s.reviewedEntries(t.Context(), "recorded", []*timeline.TimelineEntry{nav}, []*timeline.TimelineEntry{edit})
	require.ErrorContains(t, err, "navigation evidence")
}

func TestRecordedReviewNeverWidensRedactedTargets(t *testing.T) {
	target := observedClick(1)
	target.Id = uuid.NewString()
	target.Action = &a.ActionDefinition{Type: a.ActionType_ACTION_TYPE_DRAG_DROP, Params: &a.ActionDefinition_DragDrop{DragDrop: &a.DragDropParams{SourceSelector: "#source", TargetSelector: proto.String("[data-token=\"private\"]")}}}
	require.NoError(t, driver.PrepareRecordedEntry(target, "recorded"))
	require.NotContains(t, target.String(), "private")
	_, err := generateWorkflowFromTimelineEntries([]*timeline.TimelineEntry{target}, nil)
	require.ErrorContains(t, err, "public selector")
}
