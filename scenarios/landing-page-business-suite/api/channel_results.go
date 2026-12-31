package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"landing-page-business-suite-api/internal/metrics"
)

func (s *Server) channelResults(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	campaign := r.URL.Query().Get("campaign")
	if strings.TrimSpace(campaign) == "" || len([]rune(campaign)) > 128 || len(r.URL.Query()["campaign"]) != 1 {
		http.Error(w, "Choose one campaign tag.", http.StatusBadRequest)
		return
	}
	through := time.Now().UTC()
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	days, err := metrics.ChannelResults(ctx, s.routedDB, s.planService.BundleKey(), campaign, through)
	if err != nil {
		http.Error(w, "The channel report is unavailable.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"campaign": campaign, "through": through, "days": days})
}
