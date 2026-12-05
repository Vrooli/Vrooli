package diagnostics

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
)

func (h *moduleHandler) calendarTarget(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	configured := strings.TrimSpace(h.config.PersonalPlannerUIURL)
	address, err := url.Parse(configured)
	if configured == "" && h.config.ResolveExternalURL != nil {
		host := discovery.ExternalHost(req)
		if h, _, splitErr := net.SplitHostPort(host); splitErr == nil {
			host = h
		}
		// The platform can resolve the browser's same-machine Planner. Remote
		// deployments may set an explicit verified browser destination.
		if ip := net.ParseIP(strings.Trim(host, "[]")); host == "localhost" || (ip != nil && ip.IsLoopback()) {
			ctx, cancel := context.WithTimeout(req.Context(), time.Second)
			defer cancel()
			if found, resolveErr := h.config.ResolveExternalURL(ctx, "personal-planner", host); resolveErr == nil {
				address, err = url.Parse(found)
			}
		}
	}
	data := struct {
		URL string `json:"url"`
	}{}
	if err == nil && address != nil && address.Host != "" && address.User == nil && address.RawQuery == "" && address.Fragment == "" &&
		(address.Scheme == "https" || address.Scheme == "http") {
		data.URL = address.String()
	}
	_ = json.NewEncoder(w).Encode(data)
}
