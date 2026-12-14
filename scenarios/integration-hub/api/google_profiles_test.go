package main

import (
	"bytes"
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

type profileCredentialFixture struct {
	version    string
	configured bool
}

func (*profileCredentialFixture) Provision(context.Context, CredentialProvisionRequest) error {
	return nil
}

func (f *profileCredentialFixture) Status(context.Context, string, string) (CredentialStatus, error) {
	return CredentialStatus{Configured: f.configured, ProviderState: "available", Version: f.version}, nil
}
func (*profileCredentialFixture) Delete(context.Context, string, string) error { return nil }
func TestGoogleProfileOwnerScopeAndCurrentCredentialVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	credentials := &profileCredentialFixture{configured: true, version: strings.Repeat("a", 32)}
	profiles := googleProfiles{store: store, credentials: credentials}
	if err = profiles.Put(t.Context(), "owner", "work", googleauth.WebClient, "client-id", "https://example.test/oauth/callback"); err != nil {
		t.Fatal(err)
	}
	if _, err = profiles.Get("other", "work"); err == nil {
		t.Fatal("cross-owner profile exposed")
	}
	resolved, err := profiles.ResolveProfile(context.Background(), "owner", "work")
	if err != nil || resolved.ClientSecretVersion != credentials.version || resolved.ClientSecretRef != googleProfileSecret("owner", "work") {
		t.Fatalf("resolve %+v %v", resolved, err)
	}
	credentials.version = strings.Repeat("b", 32)
	next, err := profiles.ResolveProfile(context.Background(), "owner", "work")
	if err != nil || next.ClientSecretVersion == resolved.ClientSecretVersion {
		t.Fatalf("rotation: %+v %v", next, err)
	}
	credentials.configured = false
	if _, err = profiles.ResolveProfile(context.Background(), "owner", "work"); err == nil {
		t.Fatal("missing secret resolved")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "synthetic-secret") || strings.Contains(string(content), strings.Repeat("b", 32)) {
		t.Fatal("secret or active version persisted")
	}
	reopened, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = (googleProfiles{store: reopened}).Get("owner", "work"); err != nil {
		t.Fatalf("restart: %v", err)
	}
}

func TestGoogleProfileHandlerRequiresVerifiedHumanAndRejectsSecretInputs(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := googleProfileHandler(googleProfiles{store: store})
	payload := `{"id":"work","kind":"web","client_id":"client","redirect_uri":"https://example.test/callback"}`
	req := httptest.NewRequest(http.MethodPut, "/api/v1/integrations/google/client-profile", strings.NewReader(payload))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("anonymous %d", w.Code)
	}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, ExpiresAt: time.Now().Add(time.Hour)}
	send := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, "/api/v1/integrations/google/client-profile", strings.NewReader(body))
		r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		return out
	}
	bad := send(`{"id":"work","kind":"web","client_id":"client","redirect_uri":"https://example.test/callback","client_secret":"do-not-store"}`)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("secret input %d", bad.Code)
	}
	good := send(payload)
	if good.Code != http.StatusOK {
		t.Fatalf("save %d %s", good.Code, good.Body.String())
	}
	var result googleProfileResponse
	if err = json.NewDecoder(bytes.NewReader(good.Body.Bytes())).Decode(&result); err != nil || result.CredentialRef != googleProfileSecret("owner", "work") || result.CredentialField != googleClientSecretField {
		t.Fatalf("response %+v %v", result, err)
	}
	p.Verified = false
	if out := send(payload); out.Code != http.StatusForbidden {
		t.Fatalf("unverified %d", out.Code)
	}
}
