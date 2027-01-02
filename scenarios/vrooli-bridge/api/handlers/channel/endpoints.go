package channel

import (
	"vrooli-bridge/internal/module"

	presenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence/presence_v1connect"
)

// Endpoints describes the channel module's public surface: the Connect
// PresenceService heartbeat RPC and the SSE dial-out stream (a documented REST
// ops-probe exception — a long-lived text/event-stream consumed by the node's
// EventSource directly, no Connect client).
var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "presence_report_heartbeat",
		Path:        presenceconnect.PresenceServiceReportHeartbeatProcedure,
		Method:      "POST",
		Summary:     "Report a node heartbeat",
		Description: "Node-facing: records a node's liveness + self-reported readiness in the presence hub and persists last-seen. Returns the protocol compatibility verdict. Called by the node-agent, not an operator.",
		Category:    "channel",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"heartbeat": "Heartbeat (node_id, sequence, health, sent_at)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"compatibility": "CompatibilityStatus"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing node id"},
		},
		Examples: []module.Example{
			{Name: "Heartbeat", Curl: "curl http://localhost:${API_PORT}/vrooli.vrooli_bridge.v1.presence.PresenceService/ReportHeartbeat -H 'Content-Type: application/json' -d '{\"heartbeat\":{\"node_id\":\"abc123\",\"health\":{\"toolchain_present\":true}}}'"},
		},
	},
	{
		ID:          "channel_events",
		Path:        "/api/v1/channel/events",
		Method:      "GET",
		Summary:     "Open the dial-out channel",
		Description: "Node-facing: the node opens this server-sent-events stream and holds it open; it is online for as long as the stream is held (NAT/firewall-proof — the node always initiates, no inbound port). Phase 1 sends keepalive pings; later phases push JobPush and ProvisionCommand frames down this stream. Authenticated in Phase 1 by the ?node= stub credential (X-Bridge-Node header for non-browser clients); Phase 2 replaces it with per-node Ed25519 mutual auth.",
		Category:    "channel",
		Response: &module.Schema{Type: "text/event-stream", Properties: map[string]string{
			"data": "ServerFrame (vrooli.vrooli_bridge.v1.channel.ServerFrame, protojson per SSE message in later phases)",
		}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_request", Description: "Missing node id"},
		},
		Examples: []module.Example{
			{Name: "Dial out", Curl: "curl -N 'http://localhost:${API_PORT}/api/v1/channel/events?node=abc123'"},
		},
		RESTException: &module.RESTException{
			Reason: module.RESTReasonOpsProbe,
			Note:   "Long-lived SSE stream (text/event-stream) held open by the node-agent's EventSource directly (no Connect client). Server→node push frames are the proto-typed channel.ServerFrame marshaled with protojson.",
			ProtoPayloads: &module.RESTProtoPayloads{
				// GET dial-out: no request body.
				Request: module.RESTPayload{Transport: "none", Conformance: "none"},
				// Each SSE message is a protojson-encoded ServerFrame envelope.
				Response: module.RESTPayload{ProtoFullName: "vrooli.vrooli_bridge.v1.channel.ServerFrame", Transport: "json", Conformance: "protojson"},
				// A mid-stream failure closes the stream rather than delivering a
				// structured error body; the open/handshake error is the HTTP status.
				Error: module.RESTPayload{Transport: "none", Conformance: "none"},
			},
		},
	},
	{
		ID: "channel_session", Path: "/api/v1/channel/session", Method: "GET",
		Summary:     "Open an authenticated interactive session",
		Description: "Opens a binary WebSocket session with explicit owner re-authentication, the vrooli-bridge:write node scope, bounded flow-control window, frame-rate/size limits, idle timeout and hard lifetime. Remote desktop sessions additionally bind device-control surface, lease epoch, policy revision and owner identity; SSE job delivery remains available separately.",
		Category:    "channel", Response: &module.Schema{Type: "application/octet-stream", Properties: map[string]string{"frame": "vrooli.vrooli_bridge.v1.session.Frame"}},
		Errors:        []module.ErrorDesc{{Status: 401, Code: "unauthenticated", Description: "Owner token and re-authentication required"}, {Status: 403, Code: "permission_denied", Description: "Node lacks vrooli-bridge:write scope"}},
		RESTException: &module.RESTException{Reason: module.RESTReasonOpsProbe, Note: "Bidirectional binary WebSocket; each message carries the proto-encoded v1/session Frame contract.", ProtoPayloads: &module.RESTProtoPayloads{Request: module.RESTPayload{Transport: "binary", Conformance: "transport_only"}, Response: module.RESTPayload{Transport: "binary", Conformance: "transport_only"}, Error: module.RESTPayload{Transport: "none", Conformance: "none"}}},
	},
	{
		ID: "channel_session_kill", Path: "/api/v1/channel/session/{id}", Method: "DELETE",
		Summary: "Terminate an interactive session", Description: "Owner-gated kill switch. Closes the live transport and records the terminal reason.", Category: "channel",
		Errors:        []module.ErrorDesc{{Status: 401, Code: "unauthenticated", Description: "Owner authentication required"}, {Status: 404, Code: "not_found", Description: "Session not found"}},
		RESTException: &module.RESTException{Reason: module.RESTReasonOpsProbe, Note: "Owner-gated operational control that closes the live binary WebSocket session.", ProtoPayloads: &module.RESTProtoPayloads{Request: module.RESTPayload{Transport: "none", Conformance: "none"}, Response: module.RESTPayload{Transport: "none", Conformance: "none"}, Error: module.RESTPayload{Transport: "none", Conformance: "none"}}},
	},
	{
		ID:          "presence_report_delivery_ack",
		Path:        presenceconnect.PresenceServiceReportDeliveryAckProcedure,
		Method:      "POST",
		Summary:     "Report a delivered server frame",
		Description: "Node-facing: confirms a signed server frame reached the node before the represented operation began.",
		Category:    "channel",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"ack": "DeliveryAck (frame_id, run_id or op_id, received_at)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"accepted": "boolean"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing frame id"},
			{Status: 401, Code: "unauthenticated", Description: "Missing or invalid node proof"},
			{Status: 403, Code: "permission_denied", Description: "Frame was not sent to this node"},
		},
	},
	{
		ID:          "presence_report_credential_receipt",
		Path:        presenceconnect.PresenceServiceReportCredentialReceiptProcedure,
		Method:      "POST",
		Summary:     "Report credential delivery receipt",
		Description: "Node-facing: records metadata-only acceptance or rejection of a credential push; secret values are never returned or persisted.",
		Category:    "channel",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"receipt": "CredentialReceipt (grant_id, node_id, generation, accepted, reason)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"accepted": "boolean"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing grant or node metadata"},
			{Status: 401, Code: "unauthenticated", Description: "Missing or invalid node proof"},
		},
	},
	{
		ID:          "presence_report_artifact_receipt",
		Path:        presenceconnect.PresenceServiceReportArtifactReceiptProcedure,
		Method:      "POST",
		Summary:     "Report artifact placement receipt",
		Description: "Node-facing: records metadata-only success or failure after the target agent pulls and atomically places a directed artifact.",
		Category:    "channel",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"receipt": "ArtifactReceipt (distribution_id, node_id, item_id, destination_path, accepted, reason, sha256, size_bytes)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"accepted": "boolean"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing artifact receipt metadata"},
			{Status: 401, Code: "unauthenticated", Description: "Missing or invalid node proof"},
			{Status: 403, Code: "permission_denied", Description: "Receipt does not match the distribution or target node"},
		},
	},
	{
		ID:          "presence_report_closure_shipment_receipt",
		Path:        presenceconnect.PresenceServiceReportClosureShipmentReceiptProcedure,
		Method:      "POST",
		Summary:     "Report dependency closure shipment state",
		Description: "Node-facing: persists an authenticated receipt bound to the selected closure, exact file inventory and prior/new target revision.",
		Category:    "channel",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"receipt": "ClosureShipmentReceipt (shipment, target, graph+inventory digests, revisions, stage, state, actual files)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"accepted": "boolean"}},
		Errors:      []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Missing closure shipment identity or invalid state"}, {Status: 401, Code: "unauthenticated", Description: "Missing or invalid target node proof"}, {Status: 412, Code: "failed_precondition", Description: "Receipt binding, transition or actual inventory digest is invalid"}},
	},
	{
		ID:          "presence_report_relay_response",
		Path:        presenceconnect.PresenceServiceReportRelayResponseProcedure,
		Method:      "POST",
		Summary:     "Receive an authenticated relay response",
		Description: "Node-facing: carries bounded relay output and its terminal outcome back to the waiting control-plane call.",
		Category:    "channel",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"response": "RelayResponse (correlation_id, kind, sequence, data, reason, exit_code, total_bytes)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"accepted": "boolean"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing relay correlation id or invalid response kind"},
			{Status: 401, Code: "unauthenticated", Description: "Missing or invalid node proof"},
			{Status: 403, Code: "permission_denied", Description: "Correlation does not belong to this node"},
		},
	},
	{
		ID:          "presence_report_scenario_response",
		Path:        presenceconnect.PresenceServiceReportScenarioResponseProcedure,
		Method:      "POST",
		Summary:     "Receive a proxied scenario response",
		Description: "Node-facing: carries bounded response bytes from a node-local scenario API back to the waiting target-aware call.",
		Category:    "channel",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"response": "ScenarioResponse (correlation_id, status_code, body)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"accepted": "boolean"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing scenario correlation id or invalid response"},
			{Status: 401, Code: "unauthenticated", Description: "Missing or invalid node proof"},
			{Status: 403, Code: "permission_denied", Description: "Correlation does not belong to this node"},
		},
	},
	{
		ID:          "presence_report_interactive_signal_response",
		Path:        presenceconnect.PresenceServiceReportInteractiveSignalResponseProcedure,
		Method:      "POST",
		Summary:     "Receive an authenticated interactive signal response",
		Description: "Node-facing: returns bounded opaque SDP/ICE response bytes from the node-local Device Control companion to the waiting owner signal call.",
		Category:    "channel",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"response": "InteractiveSignalResponse (channel_id, node_id, lease_epoch, request_id, accepted, payload)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"accepted": "boolean"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Missing interactive signal response identity"},
			{Status: 401, Code: "unauthenticated", Description: "Missing or invalid node proof"},
			{Status: 403, Code: "permission_denied", Description: "Response node identity does not match node proof"},
		},
	},
	{
		ID:          "presence_report_companion_response",
		Path:        presenceconnect.PresenceServiceReportCompanionResponseProcedure,
		Method:      "POST",
		Summary:     "Receive an authenticated companion lifecycle response",
		Description: "Node-facing: returns the metadata-only observation for a Bridge-managed Device Control companion operation.",
		Category:    "channel",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"response": "CompanionResponse (operation_id, node_id, state, reason_code)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"accepted": "boolean"}},
	},
	{
		ID: "presence_read_service_binary", Path: presenceconnect.PresenceServiceReadServiceBinaryProcedure, Method: "POST",
		Summary: "Give a node the program it was told to install", Description: "Node-facing: returns up to 1 MiB of the program named by a pending service command. Requires the node proof, and serves only the node that command was sent to.", Category: "channel",
	},
	{
		ID: "channel_session_frame", Path: presenceconnect.PresenceServiceReportSessionFrameProcedure, Method: "POST",
		Summary: "Receive an authenticated node session frame", Description: "Node-facing Connect-RPC for bounded session output, evidence metadata, revoke, and close events. Requires the node proof and binds the frame to its Bridge session.", Category: "channel",
	},
}
