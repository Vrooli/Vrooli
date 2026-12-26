package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEnrollmentTokenCrossesHTTPBoundary(t *testing.T) {
	db := openWorkspaceSecurityDB(t)
	t.Setenv("SECRETS_MANAGER_OWNER_BOOTSTRAP_TOKEN", "test-bootstrap")
	server := newAPIServer(db, NewLogger("test"))
	router := ownerAuthBoundary(server.routes(), newAuthenticatorVerifierFromEnv(), nil, server.handlers.passwordManager.manager)
	first := productionWorkspaceRequest(t, router, http.MethodPost, "/api/v1/enrollment/complete", "local", "unused", map[string]string{"bootstrap_token": "test-bootstrap"})
	var result struct {
		Token string `json:"owner_token"`
	}
	if first.Code != 201 || json.Unmarshal(first.Body.Bytes(), &result) != nil || result.Token == "" {
		t.Fatalf("enrollment status %d", first.Code)
	}
	for token, want := range map[string]int{result.Token: 200, "test-bootstrap": 401} {
		resp := productionWorkspaceRequest(t, router, http.MethodGet, "/api/v1/vaults/personal/status", "local", token, nil)
		if resp.Code != want {
			t.Fatalf("got %d, want %d", resp.Code, want)
		}
	}
}

func TestSetupReadinessPublicMetadataOnly(t *testing.T) {
	db := openWorkspaceSecurityDB(t)
	t.Setenv("SECRETS_MANAGER_OWNER_TOKEN", "fixture-owner-private")
	server := newAPIServer(db, NewLogger("test"))
	router := ownerAuthBoundary(server.routes(), nil, nil, server.handlers.passwordManager.manager)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/enrollment/status", nil)
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	var flags map[string]any
	if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &flags) != nil || flags["key_available"] != true || flags["passphrase_configured"] != true || flags["owner_token_configured"] != true || flags["member_configured"] != false || flags["enrolled"] != false || strings.Contains(resp.Body.String(), "fixture-owner-private") || resp.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("public setup flags incorrect or exposed a credential")
	}
}
