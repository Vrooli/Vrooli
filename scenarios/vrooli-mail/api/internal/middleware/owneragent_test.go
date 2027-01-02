package middleware

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/settings"
)

func ownerAgentPolicyRepo(t *testing.T, update func(*settings.Policy)) settings.Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(settings.Schema()); err != nil {
		t.Fatal(err)
	}
	store := settings.Store{DB: db}
	policy, err := store.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if update != nil {
		update(&policy)
		if _, err = store.Update(context.Background(), policy, policy.Revision); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func TestOwnerAgentPolicyDefaultOffDoesNotAuthorize(t *testing.T) {
	store := ownerAgentPolicyRepo(t, nil)
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Source: identity.SourceAgentProvenance, Verified: true}
	var got identity.Principal
	handler := OwnerAgentPolicy(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = identity.PrincipalFromContext(r.Context())
	}), store, func(context.Context) (string, error) { return "owner", nil }, func() time.Time { return time.Unix(100, 0) })
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req = req.WithContext(identity.WithPrincipal(req.Context(), agent))
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if got.Owner != "" || len(got.Scopes) != 0 {
		t.Fatalf("default-off policy enriched agent: %+v", got)
	}
}

func TestOwnerAgentPolicyAddsConfiguredCapabilitiesAndInfersLocalOwner(t *testing.T) {
	store := ownerAgentPolicyRepo(t, func(p *settings.Policy) {
		p.AllowOwnerAgentsRead = true
		p.AllowOwnerAgentsDraft = false
		p.ReadExpiresAtUnix = 200
	})
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Source: identity.SourceAgentProvenance, Verified: true, Scopes: []string{"agent-manager:read"}}
	var got identity.Principal
	handler := OwnerAgentPolicy(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = identity.PrincipalFromContext(r.Context())
	}), store, func(context.Context) (string, error) { return " owner ", nil }, func() time.Time { return time.Unix(100, 0) })
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req = req.WithContext(identity.WithPrincipal(req.Context(), agent))
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if got.Owner != "owner" {
		t.Fatalf("owner = %q, want owner", got.Owner)
	}
	if !contains(got.Scopes, "vrooli-mail:read") || contains(got.Scopes, "vrooli-mail:write") {
		t.Fatalf("scopes = %v, want read capability only", got.Scopes)
	}
	if !contains(got.Scopes, "vrooli-mail:phone.read") {
		t.Fatalf("phone read capability not granted alongside mail read: %v", got.Scopes)
	}
	if !contains(got.Scopes, "agent-manager:read") {
		t.Fatalf("existing scope lost: %v", got.Scopes)
	}
}

func TestOwnerAgentPolicyHonorsDeadlineAndNeverAddsSendCapability(t *testing.T) {
	store := ownerAgentPolicyRepo(t, func(p *settings.Policy) {
		p.AllowOwnerAgentsRead = true
		p.AllowOwnerAgentsDraft = true
		p.ReadExpiresAtUnix = 50
		p.DraftExpiresAtUnix = 200
	})
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Source: identity.SourceAgentProvenance, Verified: true}
	var got identity.Principal
	handler := OwnerAgentPolicy(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = identity.PrincipalFromContext(r.Context())
	}), store, func(context.Context) (string, error) { return "owner", nil }, func() time.Time { return time.Unix(100, 0) })
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req = req.WithContext(identity.WithPrincipal(req.Context(), agent))
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if contains(got.Scopes, "vrooli-mail:read") || !contains(got.Scopes, "vrooli-mail:write") {
		t.Fatalf("scopes = %v, want draft only after read deadline", got.Scopes)
	}
	if contains(got.Scopes, "vrooli-mail:destructive") {
		t.Fatalf("unexpected destructive scope: %v", got.Scopes)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
