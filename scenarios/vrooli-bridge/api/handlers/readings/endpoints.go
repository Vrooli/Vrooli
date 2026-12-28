package readings

import (
	"vrooli-bridge/internal/module"

	readingsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/readings/readings_v1connect"
)

// Endpoints describes the readings module's public surface.
var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "readings_list_readings",
		Path:        readingsconnect.ReadingsServiceListReadingsProcedure,
		Method:      "POST",
		Summary:     "Read the four basics of joined machines",
		Description: "Processor, memory, graphics memory and storage for each joined machine over the last hour. Owner-gated.",
		Category:    "readings",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"node_ids":    "array<string> (empty means every machine)",
			"latest_only": "bool",
			"looking":     "bool (ask agents for a quicker pace)",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"nodes": "array<NodeReadings>"}},
		Errors: []module.ErrorDesc{
			{Status: 401, Code: "unauthenticated", Description: "Owner token required"},
			{Status: 500, Code: "internal", Description: "Registry read failure"},
		},
		Examples: []module.Example{
			{Name: "Newest readings", Curl: "curl http://localhost:${API_PORT}/vrooli.vrooli_bridge.v1.readings.ReadingsService/ListReadings -H 'Authorization: Bearer <token>' -H 'Content-Type: application/json' -d '{\"latestOnly\":true}'"},
		},
	},
}
