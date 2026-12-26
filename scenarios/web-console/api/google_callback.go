package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// googleOAuthCallbackProxy completes the owner's Google consent in the browser.
// Google navigates here from a different origin, so a same-origin check does
// not apply; Integration Hub independently verifies the forwarded owner
// identity, state, nonce and PKCE verifier before staging a candidate.
func (s *Server) googleOAuthCallbackProxy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.hubAvailable() || !s.hubOwnerPresent(r) || delegatedHubRequest(r) {
		redirectGoogleOAuth(w, r, "error", "sign_in_required", "")
		return
	}
	query, ok := googleCallbackQuery(r.URL.Query())
	if !ok {
		redirectGoogleOAuth(w, r, "error", "invalid_callback", "")
		return
	}
	target := strings.TrimRight(strings.TrimSpace(s.integrationHubURL), "/") + googleCallbackPath
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	upstreamRequest, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		redirectGoogleOAuth(w, r, "error", "callback_failed", "")
		return
	}
	if err := s.applyOwnerHeaders(r.Context(), r, "integration-hub", upstreamRequest.Header); err != nil {
		redirectGoogleOAuth(w, r, "error", "sign_in_required", "")
		return
	}
	// Allow the Hub's 20-second token exchange plus identity verification and credential storage.
	client := hubHTTPClient(http.DefaultClient)
	client.Timeout = 35 * time.Second
	response, err := client.Do(upstreamRequest)
	if err != nil {
		redirectGoogleOAuth(w, r, "error", "callback_failed", "")
		return
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, googleProxyReplyMax+1))
	if err != nil || len(body) > googleProxyReplyMax {
		redirectGoogleOAuth(w, r, "error", "callback_failed", "")
		return
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		reason := "callback_failed"
		if query.Get("error") != "" {
			reason = "cancelled"
		} else if response.StatusCode == http.StatusPreconditionRequired {
			reason = "reauthorization_required"
		}
		redirectGoogleOAuth(w, r, "error", reason, "")
		return
	}
	candidateID, valid := googleCallbackCandidate(body)
	if !valid {
		redirectGoogleOAuth(w, r, "error", "callback_failed", "")
		return
	}
	redirectGoogleOAuth(w, r, "connected", "", candidateID)
}

func googleCallbackQuery(source url.Values) (url.Values, bool) {
	query := url.Values{}
	for _, key := range []string{"state", "code", "error"} {
		if len(source[key]) > 1 {
			return nil, false
		}
		if value := source.Get(key); value != "" {
			query.Set(key, value)
		}
	}
	if query.Get("state") == "" || (query.Get("code") == "") == (query.Get("error") == "") {
		return nil, false
	}
	return query, true
}

func googleCallbackCandidate(body []byte) (string, bool) {
	var payload struct {
		CandidateID string `json:"candidate_id"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return "", false
	}
	id := strings.TrimSpace(payload.CandidateID)
	if id == "" || len(id) > 128 {
		return "", false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return "", false
		}
	}
	return id, true
}

func redirectGoogleOAuth(w http.ResponseWriter, r *http.Request, status, reason, candidateID string) {
	query := url.Values{}
	query.Set("google_oauth", status)
	if reason != "" {
		query.Set("reason", reason)
	}
	if candidateID != "" {
		query.Set("candidate_id", candidateID)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Location", "/?"+query.Encode())
	w.WriteHeader(http.StatusSeeOther)
}
