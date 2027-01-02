package modules_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/modules"
)

func TestAllRESTExceptionsDeclarePayloadIntent(t *testing.T) {
	var missing []string
	for _, ep := range modules.AllEndpoints() {
		if ep.RESTException == nil {
			continue
		}
		payloads := ep.RESTException.ProtoPayloads
		if payloads == nil {
			missing = append(missing, ep.ID+":proto_payloads")
			continue
		}
		for role, payload := range map[string]struct{ transport, conformance string }{
			"request":  {payloads.Request.Transport, payloads.Request.Conformance},
			"response": {payloads.Response.Transport, payloads.Response.Conformance},
			"error":    {payloads.Error.Transport, payloads.Error.Conformance},
		} {
			if payload.transport == "" || payload.conformance == "" {
				missing = append(missing, ep.ID+":"+role)
			}
		}
	}
	require.Empty(t, missing, "every REST exception declares request, response and error payload intent")
}

func TestBrowserMediaRESTExceptionsDeclareTruthfulTransports(t *testing.T) {
	want := map[string]map[string]string{
		"surface_access":              {"request": "none", "response": "none", "error": "none"},
		"surface_frame":               {"request": "none", "response": "binary", "error": "json"},
		"surface_frames":              {"request": "none", "response": "binary", "error": "json"},
		"surface_h264":                {"request": "none", "response": "binary", "error": "json"},
		"surface_checkpoint":          {"request": "none", "response": "binary", "error": "json"},
		"device_target_frame":         {"request": "none", "response": "binary", "error": "json"},
		"device_target_frame_stream":  {"request": "none", "response": "binary", "error": "json"},
		"device_target_activity":      {"request": "none", "response": "application/x-ndjson", "error": "json"},
		"device_target_h264_stream":   {"request": "none", "response": "binary", "error": "json"},
		"device_target_history_image": {"request": "none", "response": "binary", "error": "json"},
		"device_target_agent_frame":   {"request": "none", "response": "binary", "error": "json"},
		"devices_frames":              {"request": "json", "response": "binary", "error": "json"},
		"devices_media_pull":          {"request": "json", "response": "binary", "error": "json"},
		"verification_evidence":       {"request": "none", "response": "binary", "error": "json"},
	}
	found := map[string]bool{}
	for _, ep := range modules.AllEndpoints() {
		roles, ok := want[ep.ID]
		if !ok {
			continue
		}
		found[ep.ID] = true
		require.NotNil(t, ep.RESTException, ep.ID)
		require.NotNil(t, ep.RESTException.ProtoPayloads, ep.ID)
		payloads := ep.RESTException.ProtoPayloads
		got := map[string]string{"request": payloads.Request.Transport, "response": payloads.Response.Transport, "error": payloads.Error.Transport}
		require.Equal(t, roles, got, ep.ID)
	}
	require.Len(t, found, len(want), "every expected media route is registered")
}
