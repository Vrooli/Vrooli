package livecapture

import (
	"testing"

	"github.com/stretchr/testify/require"
	a "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"google.golang.org/protobuf/proto"
)

func TestRecordedNavigationOutcomeIsNeverReissued(t *testing.T) {
	nav := func(source base.RecordingSource, url string) *timeline.TimelineEntry {
		entry := observedClick(1)
		entry.Context.Source = source.Enum()
		entry.Telemetry.Url = url
		entry.Action = &a.ActionDefinition{Type: a.ActionType_ACTION_TYPE_NAVIGATE, Params: &a.ActionDefinition_Navigate{
			Navigate: &a.NavigateParams{Url: url},
		}}
		return entry
	}
	initial := nav(base.RecordingSource_RECORDING_SOURCE_AUTO, "https://example.invalid/board")
	result := nav(base.RecordingSource_RECORDING_SOURCE_OBSERVATION, "https://example.invalid/receipt")
	manual := nav(base.RecordingSource_RECORDING_SOURCE_MANUAL, "https://example.invalid/history")
	click := observedClick(1)
	for _, entry := range []*timeline.TimelineEntry{initial, click, result, manual} {
		entry.Telemetry.FrameId = nil
		entry.Telemetry.FramePath = nil
	}
	original := proto.Clone(result)
	entries := []*timeline.TimelineEntry{initial, click, result, manual}
	flow, err := generateWorkflowFromTimelineEntries(entries, nil)
	require.NoError(t, err)
	var destinations []string
	var clicks int
	for _, node := range flow.Nodes {
		if n := node.Action.GetNavigate(); n != nil {
			destinations = append(destinations, n.Url)
		}
		if node.Action.GetClick() != nil {
			clicks++
		}
	}
	require.Equal(t, 1, clicks)
	require.Equal(t, []string{initial.Telemetry.Url, manual.Telemetry.Url}, destinations)
	require.True(t, proto.Equal(original, entries[2]))
	// Even an intervening same-tab transition invalidates a double click.
	require.Equal(t, []int32{1, 2}, compiledClicks(t, observedClick(1), result, observedClick(2)))
	_, err = generateWorkflowFromTimelineEntries([]*timeline.TimelineEntry{result}, nil)
	require.ErrorContains(t, err, "no timeline entries")
}
