package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

type secretCredentialFixture struct {
	configured bool
	provision  CredentialProvisionRequest
}

func (f *secretCredentialFixture) Provision(_ context.Context, request CredentialProvisionRequest) error {
	f.provision = request
	f.configured = true
	return nil
}

func (f *secretCredentialFixture) Status(_ context.Context, _, _ string) (CredentialStatus, error) {
	if !f.configured {
		return CredentialStatus{}, nil
	}
	return CredentialStatus{Configured: true, ProviderState: "available", Version: strings.Repeat("a", 32)}, nil
}

func (*secretCredentialFixture) Delete(context.Context, string, string) error { return nil }

func googleOwnerRequest(method, path, body string, verified bool) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	principal := identity.Principal{
		Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator,
		Issuer: "issuer", Verified: verified, ExpiresAt: time.Now().Add(time.Hour),
	}
	return request.WithContext(identity.WithPrincipal(request.Context(), principal))
}

func TestGoogleClientSecretHandlerStoresOnlyViaCredentialAuthority(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "connections.json")
	store, err := NewStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	credentials := &secretCredentialFixture{}
	profiles := googleProfiles{store: store, credentials: credentials}
	if err = profiles.Put(t.Context(), "owner", "work", googleauth.WebClient, "client-id", "https://console.example.test/api/v1/integrations/google/oauth/callback"); err != nil {
		t.Fatal(err)
	}
	handler := googleClientSecretHandler(profiles)
	anonymous := httptest.NewRecorder()
	handler.ServeHTTP(anonymous, httptest.NewRequest(http.MethodPost, "/api/v1/integrations/google/client-secret", strings.NewReader(`{"id":"work","client_secret":"synthetic-secret"}`)))
	if anonymous.Code != http.StatusForbidden {
		t.Fatalf("anonymous status=%d", anonymous.Code)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, googleOwnerRequest(http.MethodPost, "/api/v1/integrations/google/client-secret", `{"id":"work","client_secret":"synthetic-secret"}`, true))
	if response.Code != http.StatusOK {
		t.Fatalf("store status=%d body=%q", response.Code, response.Body.String())
	}
	if credentials.provision.Identity != googleProfileSecret("owner", "work") || credentials.provision.Field != googleClientSecretField || credentials.provision.Value != "synthetic-secret" {
		t.Fatalf("provision=%+v", credentials.provision)
	}
	if strings.Contains(response.Body.String(), "synthetic-secret") {
		t.Fatal("response exposed secret")
	}
	var result googleClientSecretResponse
	if err = json.NewDecoder(response.Body).Decode(&result); err != nil || result.ID != "work" || !result.SecretConfigured {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	profileResponse := httptest.NewRecorder()
	googleProfileHandler(profiles).ServeHTTP(profileResponse, googleOwnerRequest(http.MethodGet, "/api/v1/integrations/google/client-profile?id=work", "", true))
	if profileResponse.Code != http.StatusOK || !strings.Contains(profileResponse.Body.String(), `"secret_configured":true`) {
		t.Fatalf("profile status=%d body=%q", profileResponse.Code, profileResponse.Body.String())
	}
	persisted, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted), "synthetic-secret") {
		t.Fatal("secret persisted in connection metadata")
	}
}

func TestGoogleClientSecretRejectsUnknownDesktopAndMalformedInput(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	credentials := &secretCredentialFixture{}
	profiles := googleProfiles{store: store, credentials: credentials}
	if err = profiles.Put(t.Context(), "owner", "desktop", googleauth.DesktopClient, "client-id", "http://127.0.0.1:48123/oauth/callback"); err != nil {
		t.Fatal(err)
	}
	handler := googleClientSecretHandler(profiles)
	for _, body := range []string{
		`{"id":"missing","client_secret":"secret"}`,
		`{"id":"desktop","client_secret":"secret"}`,
		`{"id":"desktop","client_secret":""}`,
		`{"id":"desktop","client_secret":"secret","extra":"nope"}`,
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, googleOwnerRequest(http.MethodPost, "/api/v1/integrations/google/client-secret", body, true))
		if response.Code < 400 {
			t.Fatalf("body=%s status=%d", body, response.Code)
		}
	}
	if credentials.provision.Value != "" {
		t.Fatalf("unexpected provision: %+v", credentials.provision)
	}
}
