package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
)

// googleCandidateListHandler returns only owner-scoped staging metadata. It
// never reconciles credentials, selects a candidate, or activates a binding.
func googleCandidateListHandler(stager googleCandidateStager) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleOAuthHeaders(w)
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		owner, err := googleProfileOwner(r.Context())
		if err != nil {
			http.Error(w, "verified owner required", http.StatusForbidden)
			return
		}
		if stager.store == nil {
			http.Error(w, "candidate list unavailable", http.StatusServiceUnavailable)
			return
		}
		query := r.URL.Query()
		if len(query["after"]) > 1 || len(query["limit"]) > 1 {
			http.Error(w, "invalid pagination", http.StatusBadRequest)
			return
		}
		after := query.Get("after")
		limit := 50
		if query.Has("limit") {
			limit, err = strconv.Atoi(query.Get("limit"))
			if err != nil {
				http.Error(w, "invalid pagination", http.StatusBadRequest)
				return
			}
		}
		if limit < 1 || limit > 100 || (after != "" && !validAttemptID(after)) {
			http.Error(w, "invalid pagination", http.StatusBadRequest)
			return
		}
		stager.store.mu.Lock()
		items := make([]googleCandidateResponse, 0)
		for key, c := range stager.store.data.GoogleCandidates {
			if c.Owner != owner || !validAttemptID(c.ID) || c.ID <= after || key != googleCandidateKey(owner, c.ID) || c.CredentialRef != googleCandidateCredential(owner, c.ID) || (c.Status != "provisioning" && c.Status != "pending_selection" && c.Status != "selected") {
				continue
			}
			item := googleCandidateResponse{ID: c.ID, Email: c.Email, Scopes: append([]string(nil), c.Scopes...), Status: c.Status}
			if c.Status == "selected" {
				item.ConnectionID = googleConnectionID(c.ID)
			}
			items = append(items, item)
		}
		stager.store.mu.Unlock()
		sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
		next := ""
		if len(items) > limit {
			items = items[:limit]
			next = items[len(items)-1].ID
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Candidates []googleCandidateResponse `json:"candidates"`
			Next       string                    `json:"next_after,omitempty"`
		}{items, next})
	})
}
