package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/scenarios/compute-manager/workloads"
	"scenario-to-cloud/computemanager"
	"scenario-to-cloud/internal/httputil"
)

// This is a desktop operator preflight. It never advertises available jobs.
func (s *Server) handleCapacityReview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, message string) {
		httputil.WriteAPIError(w, status, httputil.APIError{Code: code, Message: message})
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	id := query.Get("instance_id")
	if err != nil || len(query) != 2 || len(query["instance_id"]) != 1 || len(query["offer_id"]) != 1 || query.Get("offer_id") != workloads.Verification().OfferId || id == "" || len(id) > 128 || strings.TrimSpace(id) != id || strings.ContainsAny(id, "/\\\x00\n\r\t") {
		fail(http.StatusBadRequest, "invalid_capacity_selection", "Supply one website-verification offer_id and one Compute Manager instance_id.")
		return
	}
	reader, ok := s.computeManager.(computemanager.CapacityReader)
	if !ok {
		fail(http.StatusServiceUnavailable, "capacity_unavailable", "Compute Manager capacity review is unavailable.")
		return
	}
	ctx, cancel := context.WithTimeout(computemanager.WithLocalSession(r.Context(), r.Header), 5*time.Second)
	defer cancel()
	review, err := reader.ReviewCapacity(ctx, id)
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeUnauthenticated, connect.CodePermissionDenied:
			fail(http.StatusForbidden, "desktop_session_required", "Review this rental from a verified desktop session.")
		case connect.CodeNotFound:
			fail(http.StatusNotFound, "capacity_not_found", "The selected rental or its receipt is unavailable.")
		default:
			fail(http.StatusServiceUnavailable, "capacity_unavailable", "Compute Manager could not verify this rental.")
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, review)
}
