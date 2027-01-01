package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"seo-optimizer-api/internal/measurement"
)

// Keep the legacy 404 alert operation restricted to operator-managed hosts.
// Project URLs are user input and never extend this network allowlist.
func measurementCheckURL(sink measurement.AlertSink, hosts string) http.HandlerFunc {
	allowed := func(u *url.URL) bool {
		if u.User != nil || u.Scheme != "https" || u.Host == "" || u.Port() != "" {
			return false
		}
		for _, host := range strings.Split(hosts, ",") {
			if strings.EqualFold(strings.TrimSpace(host), u.Host) {
				return true
			}
		}
		return false
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", 405)
			return
		}
		if _, ok := workspaceActor(w, r); !ok {
			return
		}
		var req struct {
			URL string `json:"url"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) != nil {
			http.Error(w, "Invalid request body", 400)
			return
		}
		u, err := url.ParseRequestURI(req.URL)
		if err != nil || !allowed(u) {
			http.Error(w, "Use an HTTPS address on a configured monitoring host", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 5 || !allowed(next.URL) {
				return http.ErrUseLastResponse
			}
			return nil
		}}
		status, err := measurement.CheckURL(ctx, client, sink, req.URL)
		if err != nil {
			http.Error(w, "URL check failed", 502)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "alert_raised": status == 404})
	}
}
