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
		after, limit, valid := candidatePagination(r)
		if !valid {
			http.Error(w, "invalid pagination", http.StatusBadRequest)
			return
		}
		writeGoogleCandidatePage(w, stager.store, owner, after, limit)
	})
}

func candidatePagination(r *http.Request) (after string, limit int, ok bool) {
	query := r.URL.Query()
	if len(query["after"]) > 1 || len(query["limit"]) > 1 {
		return "", 0, false
	}
	after, limit = query.Get("after"), 50
	if query.Has("limit") {
		parsed, err := strconv.Atoi(query.Get("limit"))
		if err != nil {
			return "", 0, false
		}
		limit = parsed
	}
	return after, limit, limit >= 1 && limit <= 100 && (after == "" || validAttemptID(after))
}

func writeGoogleCandidatePage(w http.ResponseWriter, store *Store, owner, after string, limit int) {
	store.mu.Lock()
	items := ownerCandidateItems(store.data.GoogleCandidates, owner, after)
	store.mu.Unlock()
	page, next := paginateGoogleCandidates(items, limit)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Candidates []googleCandidateResponse `json:"candidates"`
		Next       string                    `json:"next_after,omitempty"`
	}{page, next})
}

func ownerCandidateItems(candidates map[string]googleCandidate, owner, after string) []googleCandidateResponse {
	items := make([]googleCandidateResponse, 0)
	for key, candidate := range candidates {
		if !candidateListable(key, candidate, owner, after) {
			continue
		}
		item := googleCandidateResponse{ID: candidate.ID, Email: candidate.Email, Scopes: append([]string(nil), candidate.Scopes...), Status: candidate.Status}
		if candidate.Status == "selected" {
			item.ConnectionID = googleConnectionID(candidate.ID)
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items
}

func candidateListable(key string, candidate googleCandidate, owner, after string) bool {
	return candidate.Owner == owner && validAttemptID(candidate.ID) && candidate.ID > after && key == googleCandidateKey(owner, candidate.ID) && candidate.CredentialRef == googleCandidateCredential(owner, candidate.ID) && (candidate.Status == "provisioning" || candidate.Status == "pending_selection" || candidate.Status == "selected")
}

func paginateGoogleCandidates(items []googleCandidateResponse, limit int) ([]googleCandidateResponse, string) {
	if len(items) <= limit {
		return items, ""
	}
	page := items[:limit]
	return page, page[len(page)-1].ID
}
