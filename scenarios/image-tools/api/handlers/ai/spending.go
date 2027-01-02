package ai

import (
	"encoding/json"
	"net/http"

	"image-tools/internal/access"
	"image-tools/internal/httpx"
	"image-tools/internal/module"
)

func spendingEndpoint() module.EndpointDescriptor {
	const description = "This computer shows the owner's recorded and pending online costs this UTC month and the service limits. Other owners' spending stays private."
	rule := module.BrowserRESTException(description)
	rule.ProtoPayloads.Request = module.RESTPayload{Transport: "none", Conformance: "none"}
	return module.EndpointDescriptor{
		ID: "ai_spending", Method: http.MethodGet, Path: "/api/v1/ai/spending", Summary: "Review online spending", Description: description, Category: "ai", RESTException: rule,
		Response: &module.Schema{Type: "object", Properties: map[string]string{"recorded_usd": "number", "pending_usd": "number", "daily_limit_usd": "number", "default_job_limit_usd": "number", "resets_at": "string"}},
	}
}

func (h *Deps) spending(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")
	if access.Guest(ctx) || access.Caller(ctx).Kind != "owner" {
		httpx.WriteError(w, 403, httpx.CodeForbidden, "Only the owner can review spending.")
		return
	}
	summary, err := h.Engine.MonthlySpending(ctx)
	if err != nil {
		httpx.WriteError(w, 503, httpx.CodeUnavailable, "Could not verify online spending.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(summary)
}
