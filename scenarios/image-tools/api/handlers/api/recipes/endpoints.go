package recipes

import "image-tools/internal/module"

var Endpoints = []module.EndpointDescriptor{
	{
		ID: "recipes_create", Path: "/api/v1/recipes", Method: "POST", Category: "recipes",
		Summary: "Create a durable book-art recipe", Description: "Snapshots one supported book-art preset and advances native AI and print-preparation child jobs.",
		RESTException: module.BrowserRESTException("Requires the authenticated collection owner with write capability; idempotency is scoped to that owner."),
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"operation_id": "UUID", "preset_id": "supported book_art_* preset", "params": "AIParams protojson", "width_in": "number", "height_in": "number"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "UUID", "status": "running|completed|failed|cancelled", "stages": "ordered recipe stage state"}},
	},
	{
		ID: "recipes_get", Path: "/api/v1/recipes/{id}", Method: "GET", Category: "recipes",
		Summary: "Read a book-art recipe", Description: "Returns the frozen preset, ordered stage state, child job references, attempt history, and retained outputs for the authenticated owner.",
		RESTException: module.BrowserRESTException("Recipe state is owner-scoped to the same identity partition as the photo library."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "UUID", "snapshot": "frozen preset and parameters", "stages": "ordered stages with child attempts"}},
	},
	{
		ID: "recipes_retry_stage", Path: "/api/v1/recipes/{id}/stages/{stage}/retry", Method: "POST", Category: "recipes",
		Summary: "Retry a failed recipe stage", Description: "Creates a new stable child operation UUID for an explicit retry of a failed stage.",
		RESTException: module.BrowserRESTException("Requires the authenticated recipe owner with write capability and records a new native child attempt."),
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"id": "UUID", "status": "running|completed|failed|cancelled", "stages": "ordered recipe stage state"}},
	},
}
