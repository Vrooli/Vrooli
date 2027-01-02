package access

import (
	"vrooli-bridge/internal/module"

	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access/access_v1connect"
)

var refusals = []module.ErrorDesc{
	{Status: 400, Code: "invalid_argument", Description: "A field is missing or not known"},
	{Status: 400, Code: "failed_precondition", Description: "It cannot be asked or answered now; the message says why"},
	{Status: 401, Code: "unauthenticated", Description: "The caller is not known, or may not do this"},
	{Status: 404, Code: "not_found", Description: "There is no such computer or question"},
}

// Endpoints describes the access module's public surface.
var Endpoints = []module.EndpointDescriptor{
	{
		ID: "access_ask_for_more", Path: accessconnect.AccessServiceAskForMoreProcedure, Method: "POST", Category: "access",
		Summary: "Ask a computer to lift its own limit", Description: "Sends one question to a person at a computer that limits itself. Without such a limit there is nothing to ask, and the message says so. Everybody known to Bridge may ask, an agent too. While one is open for this computer and level, that one is answered. After a no the same question waits a day.",
		Request: &module.Schema{Type: "object", Properties: map[string]string{"node_id": "string", "level": "string (operate or full-control)", "reason": "string (plain words)", "asked_by": "string (the app or person that asks)"}}, Response: &module.Schema{Type: "object", Properties: map[string]string{"ask": "Ask"}}, Errors: refusals,
		Examples: []module.Example{{Name: "Ask a computer to lift its own limit", Curl: "curl http://localhost:${API_PORT}/vrooli.vrooli_bridge.v1.access.AccessService/AskForMore -H 'Authorization: Bearer <token>' -H 'Content-Type: application/json' -d '{}'"}},
	},
	{
		ID: "access_get_ask", Path: accessconnect.AccessServiceGetAskProcedure, Method: "POST", Category: "access",
		Summary: "Read what became of a question", Description: "Waiting, allowed, refused or expired, and whether it reached that computer.",
		Request: &module.Schema{Type: "object", Properties: map[string]string{"id": "string"}}, Response: &module.Schema{Type: "object", Properties: map[string]string{"ask": "Ask"}}, Errors: refusals,
		Examples: []module.Example{{Name: "Read what became of a question", Curl: "curl http://localhost:${API_PORT}/vrooli.vrooli_bridge.v1.access.AccessService/GetAsk -H 'Authorization: Bearer <token>' -H 'Content-Type: application/json' -d '{}'"}},
	},
	{
		ID: "access_list_asks", Path: accessconnect.AccessServiceListAsksProcedure, Method: "POST", Category: "access",
		Summary: "List what was asked from here", Description: "Newest first, of one computer or of all.",
		Request: &module.Schema{Type: "object", Properties: map[string]string{"node_id": "string (empty means all)"}}, Response: &module.Schema{Type: "object", Properties: map[string]string{"asks": "array<Ask>"}}, Errors: refusals,
		Examples: []module.Example{{Name: "List what was asked from here", Curl: "curl http://localhost:${API_PORT}/vrooli.vrooli_bridge.v1.access.AccessService/ListAsks -H 'Authorization: Bearer <token>' -H 'Content-Type: application/json' -d '{}'"}},
	},
	{
		ID: "access_list_received", Path: accessconnect.AccessServiceListReceivedAsksProcedure, Method: "POST", Category: "access",
		Summary: "List what other computers ask of this one", Description: "Only what waits for an answer, and the limit of this computer: who set it, and when.",
		Request: &module.Schema{Type: "object", Properties: map[string]string{}}, Response: &module.Schema{Type: "object", Properties: map[string]string{"asks": "array<Ask>", "allowed_level": "string (look-only, operate or full-control)", "limit_set_by": "string", "limit_set_at": "timestamp", "joined": "bool", "limit_unreadable": "bool"}}, Errors: refusals,
		Examples: []module.Example{{Name: "List what other computers ask of this one", Curl: "curl http://localhost:${API_PORT}/vrooli.vrooli_bridge.v1.access.AccessService/ListReceivedAsks -H 'Authorization: Bearer <token>' -H 'Content-Type: application/json' -d '{}'"}},
	},
	{
		ID: "access_answer_received", Path: accessconnect.AccessServiceAnswerReceivedAskProcedure, Method: "POST", Category: "access",
		Summary: "Say yes or no to another computer", Description: "Only a verified person, never an agent. A yes lifts the limit as far as was asked.",
		Request: &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "allow": "bool"}}, Response: &module.Schema{Type: "object", Properties: map[string]string{"ask": "Ask"}}, Errors: refusals,
		Examples: []module.Example{{Name: "Say yes or no to another computer", Curl: "curl http://localhost:${API_PORT}/vrooli.vrooli_bridge.v1.access.AccessService/AnswerReceivedAsk -H 'Authorization: Bearer <token>' -H 'Content-Type: application/json' -d '{}'"}},
	},
	{
		ID: "access_set_limit", Path: accessconnect.AccessServiceSetLimitProcedure, Method: "POST", Category: "access",
		Summary: "Limit what the first computer may do here", Description: "Counts at once, also for what is running. full-control takes the limit away. Only a verified person at this computer, never an agent and never through the first computer.",
		Request: &module.Schema{Type: "object", Properties: map[string]string{"level": "string (look-only, operate or full-control)"}}, Response: &module.Schema{Type: "object", Properties: map[string]string{"allowed_level": "string"}}, Errors: refusals,
		Examples: []module.Example{{Name: "Limit what the first computer may do here", Curl: "curl http://localhost:${API_PORT}/vrooli.vrooli_bridge.v1.access.AccessService/SetLimit -H 'Authorization: Bearer <token>' -H 'Content-Type: application/json' -d '{\"level\":\"operate\"}'"}},
	},
	{
		ID: "access_report_answer", Path: accessconnect.AccessServiceReportAnswerProcedure, Method: "POST", Category: "access",
		Summary: "Bring an answer back", Description: "Called by the node agent with its node proof.",
		Request: &module.Schema{Type: "object", Properties: map[string]string{"ask_id": "string", "node_id": "string", "allowed": "bool", "answered_by": "string", "answered_at": "timestamp (absent means that it only arrived)"}}, Response: &module.Schema{Type: "object", Properties: map[string]string{}}, Errors: refusals,
		Examples: []module.Example{{Name: "Bring an answer back", Curl: "curl http://localhost:${API_PORT}/vrooli.vrooli_bridge.v1.access.AccessService/ReportAnswer -H 'Authorization: Bearer <token>' -H 'Content-Type: application/json' -d '{}'"}},
	},
}
