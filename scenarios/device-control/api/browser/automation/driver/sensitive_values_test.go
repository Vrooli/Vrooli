package driver

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basdomain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRedactSensitiveTimelineEntryClearsOrdinaryInputValue(t *testing.T) {
	const sentinel = "BAS_SYNTHETIC_TIMELINE_TEXT_SECRET_ee3c"
	entry := &bastimeline.TimelineEntry{Action: &basactions.ActionDefinition{
		Type:   basactions.ActionType_ACTION_TYPE_INPUT,
		Params: &basactions.ActionDefinition_Input{Input: &basactions.InputParams{Selector: "#email", Value: sentinel}},
		Metadata: &basactions.ActionMetadata{ElementSnapshot: &basdomain.ElementMeta{
			TagName: "input", InnerText: sentinel, Attributes: map[string]string{"type": "text", "value": sentinel},
		}},
	}}
	require.True(t, RedactSensitiveTimelineEntry(entry))
	encoded, err := protojson.Marshal(entry)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), sentinel)
}

func TestGetRecordedActionsRedactsBufferedTimelineWithoutRebuildingLegacyActions(t *testing.T) {
	const secret = "BAS_SYNTHETIC_BUFFERED_SECRET_735e"
	entry := &bastimeline.TimelineEntry{
		Id: uuid.NewString(), Timestamp: timestamppb.Now(),
		Action: &basactions.ActionDefinition{
			Type:   basactions.ActionType_ACTION_TYPE_INPUT,
			Params: &basactions.ActionDefinition_Input{Input: &basactions.InputParams{Selector: "#password", Value: secret}},
			Metadata: &basactions.ActionMetadata{ElementSnapshot: &basdomain.ElementMeta{
				TagName: "input", InnerText: secret, Attributes: map[string]string{"type": "password", "value": secret},
			}},
		},
	}
	entryJSON, err := protojson.Marshal(entry)
	require.NoError(t, err)
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(map[string]interface{}{
			"session_id": "synthetic-session",
			"entries":    []json.RawMessage{entryJSON}, "count": 1,
		}))
	}))
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	require.NoError(t, err)

	response, err := client.GetRecordedActions(t.Context(), "synthetic-session", "execution", "lease")
	require.NoError(t, err)
	safe, err := protojson.Marshal(response)
	require.NoError(t, err)
	require.NotContains(t, string(safe), secret)
	require.True(t, response.Entries[0].GetContext().GetNeedsConfirmation())
	require.Len(t, response.Entries, 1)
	require.Empty(t, response.Entries[0].GetAction().GetInput().GetValue())
	require.Empty(t, response.Entries[0].GetAction().GetMetadata().GetElementSnapshot().GetInnerText())
	require.NotContains(t, response.Entries[0].GetAction().GetMetadata().GetElementSnapshot().GetAttributes(), "value")
}

func TestPrepareRecordedEntryRetainsOnlyRecordingEvidence(t *testing.T) {
	const secret = "fake-marker-4"
	e := &bastimeline.TimelineEntry{
		Id: uuid.NewString(), Timestamp: timestamppb.Now(), TraceId: proto.String(secret),
		CorrelationId: proto.String(secret), StepIndex: proto.Int32(1), NodeId: proto.String(secret),
		Action: &basactions.ActionDefinition{
			Type:   basactions.ActionType_ACTION_TYPE_INPUT,
			Params: &basactions.ActionDefinition_Input{Input: &basactions.InputParams{Selector: "#amount", Value: secret}},
			Metadata: &basactions.ActionMetadata{
				Label:              proto.String(secret),
				SelectorCandidates: []*basdomain.SelectorCandidate{{Value: "#amount"}, {Value: "[data-ref=\"" + secret + "\"]"}},
				ElementSnapshot:    &basdomain.ElementMeta{TagName: "input", Attributes: map[string]string{"type": "password", "data-cart": secret, "VALUE": secret, "autocomplete": "one-time-code"}, InnerText: secret, AriaLabel: secret},
			},
		},
		Telemetry: &basdomain.ActionTelemetry{Url: "https://fixture.invalid/current?identity=" + secret, DriverPageId: proto.String("one"), FramePath: []string{"#cart"}, Screenshot: &basdomain.TimelineScreenshot{Url: secret}},
	}
	require.NoError(t, PrepareRecordedEntry(e, "session"))
	require.NotContains(t, e.String(), secret)
	require.True(t, e.GetAction().GetInput().GetIsSensitive())
	require.True(t, e.GetContext().GetNeedsConfirmation())
	require.Equal(t, "https://fixture.invalid/current", e.GetTelemetry().GetUrl())
	require.Equal(t, "#cart", e.Telemetry.FramePath[0])
	require.Len(t, e.GetAction().GetMetadata().GetSelectorCandidates(), 1)
	stored := proto.CloneOf(e)
	require.NoError(t, PrepareRecordedEntry(e, "session"))
	require.True(t, proto.Equal(stored, e))
	require.Error(t, PrepareRecordedEntry(e, "different"))
	e.Context.Source = basbase.RecordingSource_RECORDING_SOURCE_OBSERVATION.Enum()
	require.Error(t, PrepareRecordedEntry(e, "session"))
}

func TestPrepareRecordedEntryCannotImportArbitraryPrograms(t *testing.T) {
	e := &bastimeline.TimelineEntry{Id: uuid.NewString(), Timestamp: timestamppb.Now(), Action: &basactions.ActionDefinition{
		Type:   basactions.ActionType_ACTION_TYPE_EVALUATE,
		Params: &basactions.ActionDefinition_Evaluate{Evaluate: &basactions.EvaluateParams{}},
	}}
	require.ErrorContains(t, PrepareRecordedEntry(e, "session"), "unsupported recorded action")
}
