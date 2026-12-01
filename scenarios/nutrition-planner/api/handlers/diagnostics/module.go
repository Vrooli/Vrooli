package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/schedule"
	"nutrition-planner/internal/artwork"
	internal "nutrition-planner/internal/diagnostics"
	"nutrition-planner/internal/module"
	"nutrition-planner/internal/workspace"
)

type moduleHandler struct {
	db         internal.SQLExecutor
	workspaces workspace.Service
	artwork    *artwork.Service
	config     Config
}

type Config struct {
	Clock                schedule.Clock
	FoodLookupConfigured bool
	AIGatewayConfigured  bool
	PersonalPlannerUIURL string
	ResolveExternalURL   func(context.Context, string, string) (string, error)
}

func Module(db internal.SQLExecutor, workspaces workspace.Service, artworkService *artwork.Service, config Config) module.Module {
	h := &moduleHandler{db: db, workspaces: workspaces, artwork: artworkService, config: config}
	return module.Module{Name: "diagnostics", Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/diagnostics", h.handle).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/calendar-target", h.calendarTarget).Methods(http.MethodGet)
	}, Endpoints: Endpoints}
}

func (h *moduleHandler) handle(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	workspaceID := req.URL.Query().Get("workspace_id")
	if workspaceID == "" {
		http.Error(w, "workspace_id is required", http.StatusBadRequest)
		return
	}
	if _, err := h.workspaces.Get(req.Context(), workspaceID, workspace.LocalOwnerSubject); err != nil {
		var forbidden workspace.ErrForbidden
		var missing workspace.ErrNotFound
		switch {
		case errors.As(err, &forbidden):
			http.Error(w, err.Error(), http.StatusForbidden)
		case errors.As(err, &missing):
			http.Error(w, err.Error(), http.StatusNotFound)
		default:
			http.Error(w, "Workspace diagnostics are unavailable.", http.StatusServiceUnavailable)
		}
		return
	}
	report, err := internal.Build(req.Context(), h.db, workspaceID, h.config.Clock.Now().UTC(), h.providerStatuses())
	if err != nil {
		http.Error(w, "Workspace diagnostics are unavailable.", http.StatusServiceUnavailable)
		return
	}
	if h.artwork != nil {
		if settings, err := h.artwork.Status(req.Context(), workspaceID); err == nil {
			report.ImageGeneration = imageGenerationStatus(settings)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(report)
}

func imageGenerationStatus(status artwork.Settings) internal.ImageGenerationStatus {
	permission := "off"
	if status.Enabled {
		permission = "local_only"
	}
	return internal.ImageGenerationStatus{
		Capability: status.Capability, Reason: status.CapabilityDetail, Permission: permission,
		QuoteAvailable: status.Enabled && status.ModelReady, DispatchAllowed: status.Enabled && status.ModelReady,
	}
}

func (h *moduleHandler) providerStatuses() []internal.ProviderStatus {
	return []internal.ProviderStatus{
		configuredStatus("nutrition_fdc", h.config.FoodLookupConfigured, "Set NUTRITION_FDC_API_KEY to enable server-side nutrition lookup."),
		configuredStatus("ai_gateway", h.config.AIGatewayConfigured, "Configure AI_GATEWAY_URL to enable optional extraction assistance."),
		{Name: "price", State: "manual", Reason: "Manual price entry remains available; no checkout adapter is enabled."},
		{Name: "receipt", State: "manual", Reason: "Receipt proposals require an explicitly configured adapter and review."},
	}
}

func configuredStatus(name string, configured bool, reason string) internal.ProviderStatus {
	if configured {
		return internal.ProviderStatus{Name: name, State: "configured", Reason: "Configuration is present; provider calls remain optional."}
	}
	return internal.ProviderStatus{Name: name, State: "not_configured", Reason: reason}
}
