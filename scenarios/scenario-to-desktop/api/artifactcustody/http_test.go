package artifactcustody

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

func TestReadRouteRequiresCapabilityAndStreamsBoundArtifact(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("candidate bytes")
	ref, err := store.Import(context.Background(), fixtureIdentity(), strings.NewReader(string(content)), "")
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal := identity.Principal{Kind: identity.ActorService, Subject: "test-genie-s2d-artifact-reader", Verified: true}
			if r.Header.Get("X-Test-Authorized") == "true" {
				principal.Scopes = []string{ReadCapability}
			}
			next.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), principal)))
		})
	}
	router := mux.NewRouter()
	RegisterReadRoute(router, store, wrap)

	denied := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/release-artifacts/"+ref.ObjectID, nil)
	router.ServeHTTP(denied, request)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("unauthorized read status = %d, want %d", denied.Code, http.StatusForbidden)
	}

	allowed := httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodGet, "/api/v1/release-artifacts/"+ref.ObjectID, nil)
	request.Header.Set("X-Test-Authorized", "true")
	router.ServeHTTP(allowed, request)
	if allowed.Code != http.StatusOK || allowed.Body.String() != string(content) {
		t.Fatalf("read response status=%d body=%q", allowed.Code, allowed.Body.String())
	}
	if allowed.Header().Get("X-Vrooli-Artifact-SHA256") != ref.SHA256 || allowed.Header().Get("Content-Length") != "15" {
		t.Fatalf("artifact headers = %#v", allowed.Header())
	}
	raw, err := base64.RawURLEncoding.DecodeString(allowed.Header().Get("X-Vrooli-Artifact-Qualification"))
	if err != nil {
		t.Fatal(err)
	}
	var got QualificationIdentity
	if err := json.Unmarshal(raw, &got); err != nil || got != ref.Qualification {
		t.Fatalf("qualification header identity = %+v, err=%v", got, err)
	}
	if removed, err := store.PruneExpired(time.Nanosecond); err != nil || removed != 1 {
		t.Fatalf("completed read left a retention lease behind: pruned=%d err=%v", removed, err)
	}
}

func TestReadRouteHidesUnknownArtifacts(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	RegisterReadRoute(router, store, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := identity.Principal{Kind: identity.ActorService, Subject: "reader", Verified: true, Scopes: []string{ReadCapability}}
			next.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
		})
	})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/release-artifacts/missing", nil))
	if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "index") {
		t.Fatalf("unknown object response status=%d body=%q", response.Code, response.Body.String())
	}
	_, err = io.Copy(io.Discard, response.Result().Body)
	if err != nil {
		t.Fatal(err)
	}
}

func TestReadRouteFailsClosedWhenAuthenticatorIsUnconfigured(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	RegisterReadRoute(router, store, authn.Middleware(authn.Config{}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/release-artifacts/unknown", nil))
	if response.Code != http.StatusForbidden {
		t.Fatalf("unconfigured authenticator read status = %d, want %d", response.Code, http.StatusForbidden)
	}
}
