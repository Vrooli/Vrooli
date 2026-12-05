package driver

import (
	"encoding/json"
	"github.com/vrooli/browser-automation-studio/internal/testutil"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basdomain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestRedactSensitiveValues(t *testing.T) {
	for _, tc := range []struct {
		name       string
		attributes map[string]string
	}{
		{name: "password", attributes: map[string]string{"type": "password"}},
		{name: "hidden", attributes: map[string]string{"type": "hidden"}},
		{name: "one-time-code", attributes: map[string]string{"type": "text", "autocomplete": "section-login one-time-code"}},
		{name: "payment", attributes: map[string]string{"type": "text", "autocomplete": "cc-number"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const secret = "BAS_SYNTHETIC_API_SECRET_43bd"
			attrs := map[string]string{"value": secret, "data-secret": secret}
			for k, v := range tc.attributes {
				attrs[k] = v
			}
			action := &RecordedAction{
				ActionType:  "type",
				ElementMeta: &ElementMeta{TagName: "input", InnerText: secret, Attributes: attrs},
				Payload:     map[string]interface{}{"text": secret, "value": secret},
			}

			require.True(t, RedactSensitiveValues(action))
			require.Empty(t, action.ElementMeta.InnerText)
			require.NotContains(t, action.ElementMeta.Attributes, "value")
			require.NotContains(t, action.ElementMeta.Attributes, "data-secret")
			require.Equal(t, "", action.Payload["text"])
			require.Equal(t, "", action.Payload["value"])
		})
	}

	ordinary := &RecordedAction{
		ActionType:  "type",
		ElementMeta: &ElementMeta{TagName: "input", InnerText: "BAS_SYNTHETIC_ORDINARY_FIELD_SECRET_98a1", Attributes: map[string]string{"type": "text", "value": "BAS_SYNTHETIC_ORDINARY_FIELD_SECRET_98a1"}},
		Payload:     map[string]interface{}{"text": "BAS_SYNTHETIC_ORDINARY_FIELD_SECRET_98a1"},
	}
	require.True(t, RedactSensitiveValues(ordinary))
	require.Empty(t, ordinary.ElementMeta.InnerText)
	require.NotContains(t, ordinary.ElementMeta.Attributes, "value")
	require.Empty(t, ordinary.Payload["text"])
	encoded, err := json.Marshal(ordinary)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "BAS_SYNTHETIC_ORDINARY_FIELD_SECRET_98a1")
}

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
		Id: "synthetic-entry",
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
			"entries":    []json.RawMessage{entryJSON},
		}))
	}))
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	require.NoError(t, err)

	response, err := client.GetRecordedActions(t.Context(), "synthetic-session", "execution", "lease")
	require.NoError(t, err)
	require.Empty(t, response.Actions)
	require.NotContains(t, string(response.Entries[0]), secret)
	require.Len(t, response.TimelineEntries, 1)
	require.Empty(t, response.TimelineEntries[0].GetAction().GetInput().GetValue())
	require.Empty(t, response.TimelineEntries[0].GetAction().GetMetadata().GetElementSnapshot().GetInnerText())
	require.NotContains(t, response.TimelineEntries[0].GetAction().GetMetadata().GetElementSnapshot().GetAttributes(), "value")
}
