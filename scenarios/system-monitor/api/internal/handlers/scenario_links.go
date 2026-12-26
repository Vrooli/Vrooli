package handlers

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
)

type scenarioLinkResponse struct {
	Scenario string `json:"scenario"`
	URL      string `json:"url"`
}

// HandleScenarioLink resolves the browser-openable interface URL of another
// scenario relative to the origin this browser used. The browser never builds
// a host, port or /apps/<scenario>/proxy path itself.
func HandleScenarioLink(w http.ResponseWriter, r *http.Request) {
	scenario := strings.TrimSpace(r.URL.Query().Get("scenario"))
	response := scenarioLinkResponse{Scenario: scenario}
	if !validScenarioSlug(scenario) {
		_ = httputil.JSON(w, response)
		return
	}
	host := discovery.ExternalHost(r)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if host != "" && !isLoopbackHostHeader(host) {
		if url, err := discovery.ResolveExternalURL(ctx, scenario, host); err == nil {
			response.URL = strings.TrimRight(url, "/")
		}
	} else if url, err := discovery.ResolveExternalURLForNotice(ctx, scenario); err == nil {
		response.URL = strings.TrimRight(url, "/")
	} else if url, retryErr := discovery.ResolveExternalURL(ctx, scenario, host); retryErr == nil {
		response.URL = strings.TrimRight(url, "/")
	}
	w.Header().Set("Cache-Control", "private, no-store")
	_ = httputil.JSON(w, response)
}

func validScenarioSlug(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for i, char := range value {
		valid := (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || (char == '-' && i > 0)
		if !valid {
			return false
		}
	}
	return true
}

func isLoopbackHostHeader(host string) bool {
	host = strings.TrimSpace(host)
	if stripped, _, err := net.SplitHostPort(host); err == nil {
		host = stripped
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
