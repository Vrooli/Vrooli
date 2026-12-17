package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

type googleClientSecretRequest struct {
	ID           string `json:"id"`
	ClientSecret string `json:"client_secret"`
}

type googleClientSecretResponse struct {
	ID               string `json:"id"`
	SecretConfigured bool   `json:"secret_configured"`
}

func googleClientSecretHandler(profiles googleProfiles) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleOAuthHeaders(w)
		if r.Method != http.MethodPost && r.Method != http.MethodPut {
			w.Header().Set("Allow", "POST, PUT")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		owner, err := googleProfileOwner(r.Context())
		if err != nil {
			http.Error(w, "verified owner required", http.StatusForbidden)
			return
		}
		request, ok := decodeGoogleClientSecretRequest(w, r)
		if !ok {
			return
		}
		if !googleProfileIsWeb(profiles, owner, request.ID) {
			http.Error(w, "web client profile required", http.StatusBadRequest)
			return
		}
		if profiles.credentials == nil {
			http.Error(w, "client secret storage unavailable", http.StatusServiceUnavailable)
			return
		}
		if err := profiles.credentials.Provision(r.Context(), CredentialProvisionRequest{
			Identity: googleProfileSecret(owner, request.ID),
			Field:    googleClientSecretField,
			Value:    request.ClientSecret,
		}); err != nil {
			http.Error(w, "client secret could not be stored", http.StatusServiceUnavailable)
			return
		}
		if !profiles.secretConfigured(r.Context(), owner, request.ID) {
			http.Error(w, "client secret could not be verified", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(googleClientSecretResponse{ID: request.ID, SecretConfigured: true})
	})
}

func decodeGoogleClientSecretRequest(w http.ResponseWriter, r *http.Request) (googleClientSecretRequest, bool) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	var request googleClientSecretRequest
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid client secret request", http.StatusBadRequest)
		return googleClientSecretRequest{}, false
	}
	request.ID = strings.TrimSpace(request.ID)
	request.ClientSecret = strings.TrimSpace(request.ClientSecret)
	if !validProfileID(request.ID) || !validGoogleClientSecret(request.ClientSecret) {
		http.Error(w, "invalid client secret request", http.StatusBadRequest)
		return googleClientSecretRequest{}, false
	}
	return request, true
}

func validGoogleClientSecret(secret string) bool {
	if secret == "" || len(secret) > 4096 {
		return false
	}
	return !bytes.ContainsAny([]byte(secret), "\r\n\x00")
}

func googleProfileIsWeb(profiles googleProfiles, owner, id string) bool {
	record, err := profiles.Get(owner, id)
	return err == nil && record.Kind == googleauth.WebClient
}
