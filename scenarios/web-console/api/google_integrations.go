package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	googleProfilePath    = "/api/v1/google/client-profile"
	googleStartPath      = "/api/v1/google/oauth/start"
	googleCandidatesPath = "/api/v1/google/oauth/candidates"
	googleCandidatePath  = "/api/v1/google/oauth/candidate"
	googleProxyBodyMax   = 8 << 10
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
	if !webConsoleSameOrigin(w, r) {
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
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s == nil || strings.TrimSpace(s.integrationHubURL) == "" {
		http.Error(w, "Google account setup unavailable", http.StatusServiceUnavailable)
		return
	}

	query := url.Values{}
	switch hubPath {
	case googleProfilePath:
		if r.Method == http.MethodGet {
			if len(r.URL.Query()["id"]) > 1 {
				http.Error(w, "invalid profile query", http.StatusBadRequest)
				return
			}
			query.Set("id", r.URL.Query().Get("id"))
		}
	case googleCandidatesPath:
		for _, key := range []string{"after", "limit"} {
			if len(r.URL.Query()[key]) > 1 {
				http.Error(w, "invalid candidate query", http.StatusBadRequest)
				return
			}
			if value := r.URL.Query().Get(key); value != "" {
				query.Set(key, value)
			}
		}
	case googleCandidatePath:
		if r.Method == http.MethodGet {
			if len(r.URL.Query()["id"]) > 1 {
				http.Error(w, "invalid candidate query", http.StatusBadRequest)
				return
			}
			query.Set("id", r.URL.Query().Get("id"))
		}
	}

	body := io.Reader(nil)
	if r.Method == http.MethodPut || r.Method == http.MethodPost {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, googleProxyBodyMax))
		if err != nil {
			http.Error(w, "request body is too large or unreadable", http.StatusRequestEntityTooLarge)
			return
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
		http.Error(w, "Google account setup unavailable", http.StatusBadGateway)
		return
	}
	for _, name := range []string{"Authorization", "Cf-Access-Jwt-Assertion"} {
		if value := strings.TrimSpace(r.Header.Get(name)); value != "" {
			upstreamRequest.Header.Set(name, value)
		}
	}
	if body != nil {
		upstreamRequest.Header.Set("Content-Type", "application/json")
	}
	ctx, cancel := contextWithHubTimeout(r)
	defer cancel()
	upstreamRequest = upstreamRequest.WithContext(ctx)
	response, err := client.Do(upstreamRequest)
	if err != nil {
		http.Error(w, "Google account setup unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, googleProxyReplyMax+1))
	if err != nil || len(responseBody) > googleProxyReplyMax {
		http.Error(w, "Google account setup response unavailable", http.StatusBadGateway)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(response.StatusCode)
	_, _ = w.Write(responseBody)
}

func contextWithHubTimeout(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 10*time.Second)
}

func (s *Server) googleProfileProxy(w http.ResponseWriter, r *http.Request) {
	s.googleIntegrationProxy(w, r, googleProfilePath, http.MethodGet, http.MethodPut)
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
