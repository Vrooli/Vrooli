package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/proto/contracts/placement"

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

// placementResults is a bounded read. POST keeps the collection of selected
// releases out of request URLs and preserves the historical GET contract.
func (s *Server) placementResults(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var q placement.Query
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	now := time.Now().UTC()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF || r.URL.RawQuery != "" {
		http.Error(w, "Invalid placement selection.", http.StatusBadRequest)
		return
	}
	if _, _, err := q.Range(now); err != nil {
		http.Error(w, "Choose unique published links within a 120-day interval.", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	report, err := metrics.PlacementResults(ctx, s.routedDB, s.planService.BundleKey(), q, now)
	if err != nil {
		http.Error(w, "The placement comparison is unavailable.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(report)
}
