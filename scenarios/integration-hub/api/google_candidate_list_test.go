package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

func TestCandidateListIsOwnerScopedPagedAndReadOnly(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	creds := &candidateCredentials{}
	stager := googleCandidateStager{store: store, credentials: creds}
	for _, x := range []struct{ owner, id string }{{"owner", strings.Repeat("a", 43)}, {"owner", strings.Repeat("b", 43)}, {"other", strings.Repeat("c", 43)}} {
		if _, err = stager.StageVerified(context.Background(), x.owner, x.id, "profile", googleauth.GoogleIdentity{Subject: x.id, Email: x.owner + "@example.test"}, "synthetic-secret", []string{"openid", "https://www.googleapis.com/auth/gmail.readonly"}); err != nil {
			t.Fatal(err)
		}
	}
	handler := googleCandidateListHandler(stager)
	request := func(owner, target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		if owner != "" {
			req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: owner, Source: identity.SourceScenarioAuthenticator, Verified: true}))
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	if got := request("", "/api/v1/integrations/google/oauth/candidates"); got.Code != http.StatusForbidden {
		t.Fatalf("anonymous: %d", got.Code)
	}
	got := request("owner", "/api/v1/integrations/google/oauth/candidates?limit=1")
	var page struct {
		Candidates []googleCandidateResponse `json:"candidates"`
		Next       string                    `json:"next_after"`
	}
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &page) != nil || len(page.Candidates) != 1 || page.Candidates[0].ID != strings.Repeat("a", 43) || page.Next != strings.Repeat("a", 43) {
		t.Fatalf("first page: %d %s", got.Code, got.Body.String())
	}
	if strings.Contains(got.Body.String(), "synthetic-secret") || strings.Contains(got.Body.String(), "credential_ref") {
		t.Fatal("credential data exposed")
	}
	got = request("owner", "/api/v1/integrations/google/oauth/candidates?limit=1&after="+page.Next)
	page = struct {
		Candidates []googleCandidateResponse `json:"candidates"`
		Next       string                    `json:"next_after"`
	}{}
	if json.Unmarshal(got.Body.Bytes(), &page) != nil || len(page.Candidates) != 1 || page.Candidates[0].ID != strings.Repeat("b", 43) || page.Next != "" {
		t.Fatalf("second page: %s", got.Body.String())
	}
	if got = request("other", "/api/v1/integrations/google/oauth/candidates"); got.Code != 200 || strings.Contains(got.Body.String(), "owner@example.test") {
		t.Fatalf("owner isolation: %d %s", got.Code, got.Body.String())
	}
	if got = request("owner", "/api/v1/integrations/google/oauth/candidates?limit=101"); got.Code != 400 {
		t.Fatalf("bad limit: %d", got.Code)
	}
	if len(store.data.Connections) != 0 {
		t.Fatal("list selected a candidate")
	}
}
