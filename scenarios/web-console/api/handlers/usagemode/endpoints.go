// Package usagemode describes the browser-facing usage-mode controls.
package usagemode

import "web-console/internal/module"

// Endpoints documents the legacy REST surface until its handlers move into a
// mounted API module. The route and descriptor stay together so the generated
// endpoint inventory remains the contract source for these operator actions.
var Endpoints = []module.EndpointDescriptor{
	{
		ID: "usage_mode_get", Path: "/api/v1/usage-mode", Method: "GET",
		Summary:     "Read active usage modes and launch model choices",
		Description: "Returns active modes, each supported agent's effective launch model, and whether the verified human may change modes.",
		Category:    "usage_mode",
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"modes": "[]UsageMode", "agents": "[]UsageModeAgent", "canControl": "bool",
		}},
		RESTException: module.BrowserRESTException("The usage-mode controls remain a browser REST surface while their handlers are migrated."),
	},
	{
		ID: "usage_mode_start", Path: "/api/v1/usage-mode/start", Method: "POST",
		Summary:     "Start or replace a usage mode",
		Description: "Requires a same-origin verified human. A mode applies to future launches and is scoped to the selected agent runner.",
		Category:    "usage_mode",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"agentId": "string", "kind": "minutes | off | reset", "minutes": "int", "windowMinutes": "int",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"modes": "[]UsageMode", "agents": "[]UsageModeAgent", "canControl": "bool",
		}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_body", Description: "Request body is not valid JSON"},
			{Status: 413, Code: "request_too_large", Description: "Request body exceeds the allowed size"},
			{Status: 400, Code: "invalid_argument", Description: "Agent or mode parameters are invalid"},
			{Status: 403, Code: "permission_denied", Description: "A verified same-origin human is required"},
			{Status: 409, Code: "usage_mode_reset_unknown", Description: "The requested quota reset cannot be established uniquely"},
			{Status: 422, Code: "usage_mode_invalid", Description: "The requested usage mode is invalid"},
			{Status: 500, Code: "internal_error", Description: "The usage mode could not be saved"},
		},
		RESTException: module.BrowserRESTException("The usage-mode controls remain a browser REST surface while their handlers are migrated."),
	},
	{
		ID: "usage_mode_end", Path: "/api/v1/usage-mode/end", Method: "POST",
		Summary:     "End an active usage mode",
		Description: "Requires a same-origin verified human and an active mode ID.",
		Category:    "usage_mode",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"id": "string"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"modes": "[]UsageMode", "agents": "[]UsageModeAgent", "canControl": "bool",
		}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_body", Description: "Request body is not valid JSON"},
			{Status: 413, Code: "request_too_large", Description: "Request body exceeds the allowed size"},
			{Status: 400, Code: "invalid_argument", Description: "A mode ID is required"},
			{Status: 403, Code: "permission_denied", Description: "A verified same-origin human is required"},
			{Status: 404, Code: "usage_mode_not_active", Description: "The usage mode is no longer active"},
			{Status: 500, Code: "internal_error", Description: "The usage mode could not be ended"},
		},
		RESTException: module.BrowserRESTException("The usage-mode controls remain a browser REST surface while their handlers are migrated."),
	},
}
