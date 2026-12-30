package readiness

import "vrooli-bridge/internal/module"

var Endpoints = []module.EndpointDescriptor{{
	ID: "bridge-readiness", Path: "/api/v1/readiness", Method: "GET", Category: "system",
	Summary: "Bridge host readiness", Description: "Owner-visible canonical endpoint, fixed port, local API check, and latest durable candidate-admission evidence.",
	Response:      &module.Schema{Type: "BridgeReadinessResult", Properties: map[string]string{"status": "string", "endpoint": "string", "port": "integer", "reachability_mode": "string", "local_api": "boolean", "checks": "object", "last_candidate": "object", "pending_join": "object", "firewall": "object", "profiles": "array"}},
	RESTException: &module.RESTException{Reason: module.RESTReasonOpsProbe, Note: "Owner-only readiness inspection; no mutation or generated workflow contract.", ProtoPayloads: &module.RESTProtoPayloads{Request: module.RESTPayload{Transport: "none", Conformance: "none"}, Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"}, Error: module.RESTPayload{Transport: "json", Conformance: "external_shape"}}},
}, {
	ID: "bridge-readiness-join-command", Path: "/api/v1/readiness/join-command", Method: "POST", Category: "system",
	Summary: "Render exact machine-side node join commands", Description: "Owner-only canonical rendering of the POSIX and Windows Bridge node join commands for the selected setup profile, node name, and endpoint. Pairing codes ride environment assignments, never join argv.",
	Request:       &module.Schema{Type: "BridgeJoinCommandRequest", Properties: map[string]string{"os": "string", "name": "string", "profile": "string", "limit": "string", "release_version": "string", "endpoint": "string", "install_base": "string", "release_base": "string", "pairing_code": "string"}},
	Response:      &module.Schema{Type: "BridgeJoinCommandResult", Properties: map[string]string{"version": "string", "os": "string", "profile": "string", "limit": "string", "release_version": "string", "control_plane_url": "string", "install_base_url": "string", "release_base_url": "string", "commands": "object"}},
	RESTException: &module.RESTException{Reason: module.RESTReasonOpsProbe, Note: "Owner-only instruction rendering; no mutation or host contact.", ProtoPayloads: &module.RESTProtoPayloads{Request: module.RESTPayload{Transport: "json", Conformance: "external_shape"}, Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"}, Error: module.RESTPayload{Transport: "json", Conformance: "external_shape"}}},
}, {
	ID: "bridge-readiness-endpoint", Path: "/api/v1/readiness/endpoint", Method: "PUT", Category: "system",
	Summary: "Configure Bridge advertised endpoint", Description: "Owner-only durable endpoint configuration used as the default for future onboarding; explicit onboarding endpoints still win.",
	Request:       &module.Schema{Type: "BridgeEndpointConfig", Properties: map[string]string{"endpoint": "string", "reachability_mode": "string"}},
	Response:      &module.Schema{Type: "BridgeReadinessResult", Properties: map[string]string{"status": "string", "endpoint": "string", "reachability_mode": "string"}},
	RESTException: &module.RESTException{Reason: module.RESTReasonOpsProbe, Note: "Owner-only host configuration; this REST operation has a dedicated CLI wrapper.", ProtoPayloads: &module.RESTProtoPayloads{Request: module.RESTPayload{Transport: "json", Conformance: "external_shape"}, Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"}, Error: module.RESTPayload{Transport: "json", Conformance: "external_shape"}}},
}, {
	ID: "bridge-readiness-firewall", Path: "/api/v1/readiness/firewall", Method: "POST", Category: "system",
	Summary: "Inspect or remediate exact Bridge UFW admission", Description: "Owner-only confirmed action through the setup-managed local privilege broker. Only the candidate source IP and Bridge port 18767 are accepted. Optional candidate_origin=\"machine\" accepts only an explicit canonical private RFC1918 IPv4 candidate in current LAN mode (not the controller endpoint) for the owner-directed machine LAN join, ignoring stale SSH admission history; omitted origin preserves exact SSH evidence matching.",
	Request:       &module.Schema{Type: "BridgeFirewallAction", Properties: map[string]string{"action": "preview|inspect|verify|allow|revoke", "candidate_ip": "string", "candidate_origin": "string: machine (optional; explicit machine LAN join)", "confirm": "boolean"}},
	Response:      &module.Schema{Type: "BridgeFirewallActionResult", Properties: map[string]string{"status": "string", "changed": "boolean", "evidence": "object", "subject": "object"}},
	RESTException: &module.RESTException{Reason: module.RESTReasonOpsProbe, Note: "Owner-only typed host action; the broker rejects arbitrary commands and this wrapper requires explicit confirmation for mutation.", ProtoPayloads: &module.RESTProtoPayloads{Request: module.RESTPayload{Transport: "json", Conformance: "external_shape"}, Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"}, Error: module.RESTPayload{Transport: "json", Conformance: "external_shape"}}},
}}
