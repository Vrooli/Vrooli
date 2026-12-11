// Package hooks owns metadata for Claude lifecycle hooks and the Web Console
// TTS-hook settings/diagnostics surface. Inbound Claude hooks remain REST
// because their request shape is third-party-owned; the same-origin TTS
// settings remain REST under the browser_surface exception.
package hooks

import "web-console/internal/module"

var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "hooks_stop",
		Path:        "/api/v1/hooks/stop",
		Method:      "POST",
		Summary:     "Claude Code Stop hook receiver",
		Description: "Inbound webhook from the Claude Code CLI fired on the Stop lifecycle event. Routes the assistant's final response into the conversation store and (when present) records agent identity for session recovery. Authenticated by the X-Hook-Token header.",
		Category:    "hooks",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonWebhookReceiver,
			Note:   "Called by the Claude Code CLI, which we do not control. Request shape is dictated by Claude Code and cannot be wrapped in a Connect client.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
	},
	{
		ID:          "hooks_prompt_submit",
		Path:        "/api/v1/hooks/prompt-submit",
		Method:      "POST",
		Summary:     "Claude Code UserPromptSubmit hook receiver",
		Description: "Inbound webhook from the Claude Code CLI fired when the user submits a prompt. Appends the prompt to the conversation store so the UI sees user turns even when typed through the agent CLI rather than the web console. Authenticated by the X-Hook-Token header.",
		Category:    "hooks",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonWebhookReceiver,
			Note:   "Called by the Claude Code CLI, which we do not control. Request shape is dictated by Claude Code and cannot be wrapped in a Connect client.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
	},
	{
		ID:          "hooks_notification",
		Path:        "/api/v1/hooks/notification",
		Method:      "POST",
		Summary:     "Claude Code Notification hook receiver",
		Description: "Inbound webhook from the Claude Code CLI fired when Claude raises a notification: a permission or question dialog (the session is waiting on the user) or the idle prompt (the turn is over). Feeds the session's activity detector, which publishes session_activity on the conversation hub. Authenticated by the X-Hook-Token header.",
		Category:    "hooks",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonWebhookReceiver,
			Note:   "Called by the Claude Code CLI, which we do not control. Request shape is dictated by Claude Code and cannot be wrapped in a Connect client.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
	},
	ttsHookEndpoint(
		"tts_hook_status", "/api/v1/tts-hook/status", "GET", "Read TTS hook status",
		"Returns hook registration, routing diagnostics, playback state, and audio-tools capability.",
		nil,
		&module.Schema{Type: "object", Properties: map[string]string{"config": "TTSHookConfig", "hookRegistered": "bool", "hookCode": "string", "hookReason": "string", "hookSettingsPath": "string", "lastHookRouting": "TTSRoutingResult", "lastHookRoutingAt": "string", "lastTailerRouting": "TTSRoutingResult", "lastTailerRoutingAt": "string", "lastHookAck": "TTSClientAck", "lastHookAckAt": "string", "lastTailerAck": "TTSClientAck", "lastTailerAckAt": "string", "lastPlaybackEvent": "TTSPlaybackEvent", "lastPlaybackAt": "string", "audioToolsCapability": "string", "audioToolsCapabilityLabel": "string"}},
	),
	ttsHookEndpoint(
		"tts_hook_config", "/api/v1/tts-hook/config", "PUT", "Update TTS hook settings",
		"Updates the Web Console TTS routing preference triple.",
		&module.Schema{Type: "object", Properties: map[string]string{"autoEnabled": "bool", "backend": "string", "startMuted": "bool"}},
		&module.Schema{Type: "object", Properties: map[string]string{"autoEnabled": "bool", "backend": "string", "startMuted": "bool"}},
		module.ErrorDesc{Status: 400, Code: "invalid_body", Description: "Configuration body is invalid"},
		module.ErrorDesc{Status: 500, Code: "internal_error", Description: "TTS hook configuration could not be saved"},
	),
	ttsHookEndpoint(
		"tts_hook_ack", "/api/v1/tts-hook/ack", "POST", "Record a TTS hook acknowledgement",
		"Records the acknowledgement stage reported by a Claude hook or Codex tailer.",
		&module.Schema{Type: "object", Properties: map[string]string{"eventId": "string", "source": "string", "sessionId": "string", "stage": "string", "backend": "string", "message": "string"}},
		nil,
		module.ErrorDesc{Status: 400, Code: "invalid_body", Description: "Acknowledgement body is invalid"},
		module.ErrorDesc{Status: 400, Code: "invalid_argument", Description: "Acknowledgement source and stage are required"},
	),
	ttsHookEndpoint(
		"tts_hook_playback", "/api/v1/tts-hook/playback", "POST", "Record a TTS playback event",
		"Records the playback stage reported by the browser.",
		&module.Schema{Type: "object", Properties: map[string]string{"source": "string", "stage": "string", "backend": "string", "sessionId": "string", "message": "string"}},
		nil,
		module.ErrorDesc{Status: 400, Code: "invalid_body", Description: "Playback event body is invalid"},
		module.ErrorDesc{Status: 400, Code: "invalid_argument", Description: "Playback source and stage are required"},
	),
}

func ttsHookEndpoint(id, path, method, summary, description string, request, response *module.Schema, errors ...module.ErrorDesc) module.EndpointDescriptor {
	responsePayload := module.RESTPayload{Transport: "json", Conformance: "external_shape"}
	if response == nil {
		responsePayload = module.RESTPayload{Transport: "none", Conformance: "none"}
	}
	return module.EndpointDescriptor{
		ID: id, Path: path, Method: method, Summary: summary, Description: description, Category: "hooks",
		Request: request, Response: response, Errors: errors,
		RESTException: &module.RESTException{
			Reason: module.RESTReasonBrowserSurface,
			Note:   "Same-origin Web Console hook diagnostics/preferences use a small JSON surface; audio capabilities remain on Connect-RPC.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Response: responsePayload,
				Error:    module.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
	}
}
