package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"web-console/internal/errorcontract"
)

const (
	googleProfilePath    = "/api/v1/integrations/google/client-profile"
	googleSecretPath     = "/api/v1/integrations/google/client-secret"
	googleStartPath      = "/api/v1/integrations/google/oauth/start"
	googleCandidatesPath = "/api/v1/integrations/google/oauth/candidates"
	googleCandidatePath  = "/api/v1/integrations/google/oauth/candidate"
	googleCallbackPath   = "/api/v1/integrations/google/oauth/callback"
	googleProxyBodyMax   = 16 << 10
	googleProxyReplyMax  = 16 << 10
)

// googleIntegrationProxy exposes only the owner's bounded Google setup
// operations. It is not a general Integration Hub proxy: paths and query keys
// are selected by the registered handler, and the verified browser identity is
// forwarded for Hub to validate independently.
func (s *Server) googleIntegrationProxy(w http.ResponseWriter, r *http.Request, hubPath string, methods ...string) {
	s.googleIntegrationProxyWithClient(w, r, http.DefaultClient, hubPath, methods...)
}

func (s *Server) googleIntegrationProxyWithClient(w http.ResponseWriter, r *http.Request, client *http.Client, hubPath string, methods ...string) {
	w.Header().Set("Cache-Control", "no-store")
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if delegatedHubRequest(r) {
		writeGoogleIntegrationFailure(w, r, hubPath, "permission_denied", "Independent owner required", nil)
		return
	}
	allowed := false
	for _, method := range methods {
		if r.Method == method {
			allowed = true
			break
		}
	}
	if !allowed {
		w.Header().Set("Allow", strings.Join(methods, ", "))
		writeGoogleIntegrationFailure(w, r, hubPath, "method_not_allowed", "The request method is not supported", nil)
		return
	}
	if !s.hubAvailable() {
		writeGoogleIntegrationFailure(w, r, hubPath, "dependency_unavailable", "Google account setup is temporarily unavailable", errors.New("Integration Hub URL is not configured"))
		return
	}

	query := url.Values{}
	switch hubPath {
	case googleProfilePath:
		if r.Method == http.MethodGet {
			if len(r.URL.Query()["id"]) > 1 {
				writeGoogleIntegrationFailure(w, r, hubPath, "invalid_argument", "Profile query is invalid", nil)
				return
			}
			query.Set("id", r.URL.Query().Get("id"))
		}
	case googleCandidatesPath:
		for _, key := range []string{"after", "limit"} {
			if len(r.URL.Query()[key]) > 1 {
				writeGoogleIntegrationFailure(w, r, hubPath, "invalid_argument", "Candidate query is invalid", nil)
				return
			}
			if value := r.URL.Query().Get(key); value != "" {
				query.Set(key, value)
			}
		}
	case googleCandidatePath:
		if r.Method == http.MethodGet {
			if len(r.URL.Query()["id"]) > 1 {
				writeGoogleIntegrationFailure(w, r, hubPath, "invalid_argument", "Candidate query is invalid", nil)
				return
			}
			query.Set("id", r.URL.Query().Get("id"))
		}
	}

	var profileID string
	body := io.Reader(nil)
	if r.Method == http.MethodPut || r.Method == http.MethodPost {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, googleProxyBodyMax))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeGoogleIntegrationFailure(w, r, hubPath, "request_too_large", "Request body exceeds the allowed size", errors.New("Google setup request body exceeded the configured limit"))
				return
			}
			writeGoogleIntegrationFailure(w, r, hubPath, "invalid_body", "Google setup request body could not be read", errors.New("Google setup request body read failed"))
			return
		}
		if hubPath == googleSecretPath {
			var input struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(data, &input) != nil || strings.TrimSpace(input.ID) == "" {
				writeGoogleIntegrationFailure(w, r, hubPath, "invalid_argument", "Google client profile is required", nil)
				return
			}
			profileID = strings.TrimSpace(input.ID)
		}
		body = bytes.NewReader(data)
	}
	base := strings.TrimRight(strings.TrimSpace(s.integrationHubURL), "/")
	target := base + hubPath
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	upstreamRequest, err := http.NewRequestWithContext(r.Context(), r.Method, target, body)
	if err != nil {
		writeGoogleIntegrationFailure(w, r, hubPath, "upstream_failed", "Google account setup is temporarily unavailable", errors.New("Integration Hub request could not be constructed"))
		return
	}
	if err := s.applyOwnerHeaders(r.Context(), r, "integration-hub", upstreamRequest.Header); err != nil {
		writeGoogleIntegrationFailure(w, r, hubPath, "permission_denied", "Verified owner access required", err)
		return
	}
	if body != nil {
		upstreamRequest.Header.Set("Content-Type", "application/json")
	}
	ctx, cancel := contextWithHubTimeout(r)
	defer cancel()
	upstreamRequest = upstreamRequest.WithContext(ctx)
	response, err := hubHTTPClient(client).Do(upstreamRequest)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			writeGoogleIntegrationFailure(w, r, hubPath, "dependency_timeout", "Google account setup did not respond in time", errors.New("Integration Hub request timed out"))
			return
		}
		writeGoogleIntegrationFailure(w, r, hubPath, "upstream_failed", "Google account setup is temporarily unavailable", errors.New("Integration Hub request failed"))
		return
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		writeGoogleIntegrationFailure(w, r, hubPath, "upstream_failed", "Google account setup redirected unexpectedly", errors.New("unexpected redirect"))
		return
	}
	// A credential write is one-way. Do not relay upstream error text,
	// extra fields or an acknowledgement for a different profile.
	if hubPath == googleSecretPath && response.StatusCode >= http.StatusBadRequest {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(response.StatusCode)
		_, _ = io.WriteString(w, `{"error":"Google client secret could not be saved"}`)
		return
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, googleProxyReplyMax+1))
	if err != nil || len(responseBody) > googleProxyReplyMax {
		cause := errors.New("Integration Hub response exceeded the configured limit")
		if err != nil {
			cause = errors.New("Integration Hub response body read failed")
		}
		writeGoogleIntegrationFailure(w, r, hubPath, "upstream_failed", "Google account setup response is unavailable", cause)
		return
	}
	if hubPath == googleSecretPath {
		var ack struct {
			ID               string `json:"id"`
			SecretConfigured bool   `json:"secret_configured"`
		}
		if json.Unmarshal(responseBody, &ack) != nil || ack.ID != profileID || !ack.SecretConfigured {
			writeGoogleIntegrationFailure(w, r, hubPath, "upstream_failed", "Google client secret storage was not confirmed", nil)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(response.StatusCode)
		_ = json.NewEncoder(w).Encode(ack)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(response.StatusCode)
	_, _ = w.Write(responseBody)
}

func writeGoogleIntegrationFailure(w http.ResponseWriter, r *http.Request, hubPath, code, message string, cause error) {
	operation := "google.integration_proxy"
	switch hubPath {
	case googleProfilePath:
		operation = "google.profile"
	case googleSecretPath:
		operation = "google.client_secret"
	case googleStartPath:
		operation = "google.oauth.start"
	case googleCandidatesPath:
		operation = "google.oauth.candidates"
	case googleCandidatePath:
		operation = "google.oauth.candidate"
	}
	errorcontract.WriteRequestFailure(w, r, operation, code, message, false, nil, cause)
}

func contextWithHubTimeout(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 10*time.Second)
}

func (s *Server) googleProfileProxy(w http.ResponseWriter, r *http.Request) {
	s.googleIntegrationProxy(w, r, googleProfilePath, http.MethodGet, http.MethodPut)
}

func (s *Server) googleSecretProxy(w http.ResponseWriter, r *http.Request) {
	s.googleIntegrationProxy(w, r, googleSecretPath, http.MethodPost, http.MethodPut)
}

func (s *Server) googleStartProxy(w http.ResponseWriter, r *http.Request) {
	s.googleIntegrationProxy(w, r, googleStartPath, http.MethodPost)
}

func (s *Server) googleCandidatesProxy(w http.ResponseWriter, r *http.Request) {
	s.googleIntegrationProxy(w, r, googleCandidatesPath, http.MethodGet)
}

func (s *Server) googleCandidateProxy(w http.ResponseWriter, r *http.Request) {
	s.googleIntegrationProxy(w, r, googleCandidatePath, http.MethodGet, http.MethodPost)
}
