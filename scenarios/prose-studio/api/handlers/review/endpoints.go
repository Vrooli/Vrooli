package review

import (
	"net/http"

	"prose-studio/internal/module"
)

// Endpoints is the machine-readable description of the review routes. The
// codegen at api/cmd/gen-endpoints reads this slice to emit
// .vrooli/endpoints.json; adding a route without regenerating fails the drift
// check. These are plain REST routes the browser review surface calls directly,
// so each is declared as a browser surface rather than a generated client call.
var Endpoints = []module.EndpointDescriptor{
	{ID: "review_piece", Path: "/api/v1/review/items/{id}/piece", Method: http.MethodPost, Category: "review",
		Summary:       "Open a verified review version at the writing desk",
		Description:   "Open a private working copy without replacing either the ledger source or earlier edits.",
		Response:      &module.Schema{Type: "ReviewLink", Properties: map[string]string{"pieceId": "string", "version": "string", "sha256": "string", "changed": "boolean"}},
		RESTException: module.BrowserContract(http.MethodPost, "Maps a ledger link to a browser editor.")},
	{ID: "review_settings", Path: "/api/v1/review/settings", Method: http.MethodGet, Summary: "Read review settings and status", Category: "review", Description: "Read the operator review schedule and notification preferences.", Response: &module.Schema{Type: "ReviewSettings", Properties: map[string]string{"settings": "object", "status": "object"}}, RESTException: module.BrowserContract(http.MethodGet, "Read by the browser settings page.")},
	{ID: "save_review_settings", Path: "/api/v1/review/settings", Method: http.MethodPut, Summary: "Update review settings", Category: "review", Description: "Save the operator review schedule and notification preferences.", Response: &module.Schema{Type: "ReviewSettings", Properties: map[string]string{"settings": "object", "status": "object"}}, RESTException: module.BrowserContract(http.MethodPut, "Saved by the browser settings page.")},
	{
		ID: "review_items", Path: "/api/v1/review/items", Method: http.MethodGet,
		Summary: "List the copy waiting for review with its number and open findings", Category: "review",
		Description: "Prose Studio's review ledger: every copy deliverable it owns, each version's number and who decided it, and what is still open. Read from the shared deliverable records.",
		Response: &module.Schema{Type: "ReviewList", Properties: map[string]string{
			"owner": "string", "count": "integer", "items": "array", "trust": "object"}},
		Examples:      []module.Example{{Name: "List review items", Curl: "curl http://localhost:${API_PORT}/api/v1/review/items"}},
		RESTException: module.BrowserContract(http.MethodGet, "Read by the in-browser review surface, which cannot use a generated Connect client."),
	},
	{
		ID: "review_item", Path: "/api/v1/review/items/{id}", Method: http.MethodGet,
		Summary: "Read one copy deliverable with its exact text and judgements", Category: "review",
		Description: "One review item: the exact reader-facing copy, its parts, and every recorded verdict and critique.",
		Response: &module.Schema{Type: "ReviewItem", Properties: map[string]string{
			"deliverable_id": "string", "version": "string", "copy": "string", "open": "array", "number": "object"}},
		RESTException: module.BrowserContract(http.MethodGet, "Read by the in-browser review surface."),
	},
	{
		ID: "review_verdict", Path: "/api/v1/review/items/{id}/verdict", Method: http.MethodPost,
		Summary: "Record a verified operator verdict on one copy version", Category: "review",
		Description: "Records the operator's rating, decision and words for one exact version through the shared deliverable-records writer.",
		Response: &module.Schema{Type: "Verdict", Properties: map[string]string{
			"deliverable_id": "string", "version": "string", "decision": "string"}},
		RESTException: module.BrowserContract(http.MethodPost, "Posted by the in-browser review surface; the shared writer validates the verdict."),
	},
	{
		ID: "review_owners", Path: "/api/v1/review/owners", Method: http.MethodGet,
		Summary: "List the improvable owners a process-level finding may name", Category: "review",
		Description:   "The declared improvable owners (skills, tools, scenarios, processes) a process-level finding names, so a verdict about the process routes to the owner's own home instead of the draft.",
		Response:      &module.Schema{Type: "ReviewOwners", Properties: map[string]string{"owners": "array"}},
		Examples:      []module.Example{{Name: "List owners", Curl: "curl http://localhost:${API_PORT}/api/v1/review/owners"}},
		RESTException: module.BrowserContract(http.MethodGet, "Read by the in-browser review surface."),
	},
	{
		ID: "review_flag", Path: "/api/v1/review/items/{id}/flag", Method: http.MethodPost,
		Summary: "Flag related drafts from a finding on one version", Category: "review",
		Description:   "Records a related-work flag: a finding on this version also concerns the named drafts' aspect. It carries no score; it opens work on the targets until each is independently assessed or dismissed.",
		Response:      &module.Schema{Type: "ReviewFlags", Properties: map[string]string{"flags": "array"}},
		RESTException: module.BrowserContract(http.MethodPost, "Posted by the in-browser review surface; the shared writer validates the flag."),
	},
}
