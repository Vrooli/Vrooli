package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/handlers"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

func TestResearchDispatchReadinessIncludesIndependentCallbackFailure(t *testing.T) {
	// No owner is wired. An authorized preflight must still diagnose the
	// reverse link, and an anonymous request must never attempt discovery.
	calls := 0
	dispatcher := managedResearchDispatcher{callback: &handlers.ResearchDispatchCallback{
		ResolveURL: func(context.Context) (string, error) {
			calls++
			return "", errors.New("private discovery detail")
		},
		Authorization: func(context.Context) (string, error) {
			t.Fatal("unexpected authorization after failed discovery")
			return "", nil
		},
	}}
	router := mux.NewRouter()
	handlers.RegisterManagedResearchDispatch(router, dispatcher)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/research/managed-dispatch?manager_runner=opencode", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden || calls != 0 {
		t.Fatalf("unverified preflight status=%d calls=%d", w.Code, calls)
	}
	principal := identity.Principal{Subject: "research-desk-agent-manager", Kind: identity.ActorService,
		Source: identity.SourceScenarioAuthenticator, Audience: "scenario-authenticator:agent-manager",
		Scopes: []string{"agent-manager:write"}, Verified: true, ExpiresAt: time.Now().Add(time.Minute)}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req.WithContext(identity.WithPrincipal(req.Context(), principal)))
	var response struct {
		Ready   bool
		Reason  string
		Reasons []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusServiceUnavailable || calls != 1 || response.Ready || response.Reason != "runtime_unavailable" ||
		!slices.Equal(response.Reasons, []string{"runtime_unavailable", "callback_unavailable"}) || strings.Contains(w.Body.String(), "private") {
		t.Fatalf("unexpected readiness status=%d calls=%d body=%s", w.Code, calls, w.Body)
	}
}
