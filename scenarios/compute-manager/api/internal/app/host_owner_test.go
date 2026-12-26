package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"compute-manager/internal/ownership"

	"github.com/vrooli/api-core/identity"
)

// Whoever presses is who Bridge sees. The session on this computer is for work
// that nobody's request is there for any more.
func TestBridgeSeesThePersonWhoPressed(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	session := "LocalSession here"
	bridge := ownerOr(func(context.Context) (string, error) { return session, nil }, "stand-in")
	pressed := ""
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Authorization", "Bearer theirs")
	r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "alice", Source: identity.SourceScenarioAuthenticator, Roles: []string{"owner"}, AuthenticationMethods: []string{"pwd"}}))
	ownership.KeepProof(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { pressed, _ = bridge(r.Context()) })).ServeHTTP(httptest.NewRecorder(), r)
	if pressed != "Bearer theirs" {
		t.Errorf("a press shows Bridge %q", pressed)
	}
	if later, _ := bridge(t.Context()); later != session {
		t.Errorf("background work shows Bridge %q", later)
	}
	session = ""
	if later, _ := bridge(t.Context()); later != "Bearer stand-in" {
		t.Errorf("without a session it shows Bridge %q", later)
	}
}
