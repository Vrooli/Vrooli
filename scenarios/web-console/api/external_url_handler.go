package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/vrooli/api-core/discovery"
)

type scenarioLinkResponse struct {
	Scenario string `json:"scenario"`
	URL      string `json:"url"`
}

type scenarioLinkResolver interface {
	ResolveExternalURL(context.Context, string, string) (string, error)
	ResolveExternalURLForNotice(context.Context, string) (string, error)
	OwnerUIResolver(*http.Request) func(context.Context, string) (string, error)
}

// The local Device Control UI is immediately usable on this machine. Routing
// that browser through the public tunnel would ask the operator to sign in.
// A tunnel can rewrite Host to loopback, so Host alone never selects this path.
func resolveScenarioLink(r *http.Request, scenario string, resolver scenarioLinkResolver) (string, error) {
	// A way back leads this browser, not a message read elsewhere.
	if r.URL.Query().Get("for") == "here" {
		return resolver.OwnerUIResolver(r)(r.Context(), scenario)
	}
	if scenario == "device-control" && localUIOrigin(r, os.Getenv("UI_PORT"), false, false) {
		return resolver.ResolveExternalURL(r.Context(), scenario, "")
	}
	return resolver.ResolveExternalURLForNotice(r.Context(), scenario)
}

// Missing installations have no link. Remote browsers only open externally
// reachable destinations, as validated by the consuming UI.
func handleExternalURL(w http.ResponseWriter, r *http.Request) {
	scenario := strings.TrimSpace(r.URL.Query().Get("scenario"))
	resp := scenarioLinkResponse{Scenario: scenario}
	if scenario != "" {
		if url, err := resolveScenarioLink(r, scenario, discovery.DefaultResolver()); err == nil {
			resp.URL = url
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}
