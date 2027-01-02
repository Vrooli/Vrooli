package deployments

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/api-core/identity"
)

func TestCloudCallerOnlyRelaysCurrentHumanToLocalOwner(t *testing.T) {
	const action = "/vrooli.deployment_manager.v1.releases.ReleasesService/Start"
	var sent bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cf-Access-Jwt-Assertion") != "fixture" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected owner headers")
		}
		sent = true
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	for _, tc := range []struct {
		kind   identity.ActorKind
		source identity.AuthSource
		path   string
		expect bool
	}{
		{identity.ActorService, identity.SourceCloudflareAccess, action, false},
		{identity.ActorHuman, identity.SourceUIFailOpen, action, false},
		{identity.ActorHuman, identity.SourceCloudflareAccess, "/unrelated", false},
		{identity.ActorHuman, identity.SourceCloudflareAccess, action, true},
	} {
		actor := identity.Principal{Kind: tc.kind, Subject: "human", Source: tc.source, Verified: true}
		ctx := identity.WithPrincipal(context.Background(), actor)
		req := httptest.NewRequest("POST", tc.path, nil).WithContext(ctx)
		req.Header.Set("Cf-Access-Jwt-Assertion", "fixture")
		req.Header.Set("Authorization", "unrelated")
		req.Header.Set("Cookie", "private")
		WithCloudCaller(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if _, ok := cloudOperatorClient(r.Context(), "https://example.invalid", server.Client()); ok {
				t.Fatal("cross-origin hop admitted")
			}
			client, ok := cloudOperatorClient(r.Context(), server.URL, server.Client())
			if ok != tc.expect {
				t.Fatalf("unexpected admission %v for %v", ok, tc)
			}
			if !ok {
				return
			}
			response, err := client.Get(server.URL + "/owner")
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusTemporaryRedirect || !sent {
				t.Fatal("owner redirect followed")
			}
		})).ServeHTTP(httptest.NewRecorder(), req)
	}
}

func TestCloudOwnerErrorKeepsRecoveryActionWithoutOwnerDetails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "private manifest fixture", http.StatusForbidden)
	}))
	defer server.Close()
	client := NewHTTPCloudHealthClientAt(server.URL, nil)
	err := client.cloudJSON(context.Background(), http.MethodGet, "/api/v1/deployments", nil, http.StatusOK, nil)
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "authorized session") || strings.Contains(err.Error(), "private manifest fixture") {
		t.Fatalf("owner error = %v", err)
	}
}

func TestCloudCallerSelectsOnlyVerifiedProof(t *testing.T) {
	for _, tc := range []struct {
		source identity.AuthSource
		local  string
		want   string
	}{
		{identity.SourcePersonalLocal, "local", "X-Vrooli-Local-Session"},
		{identity.SourcePersonalLocal, "", "Authorization"},
		{identity.SourceScenarioAuthenticator, "local", "Authorization"},
		{identity.SourceCloudflareAccess, "local", "Cf-Access-Jwt-Assertion"},
	} {
		ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "fixture", Source: tc.source, Verified: true})
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/cloud/candidates/build", nil)
		req.Header.Set("Authorization", "bearer")
		req.Header.Set("X-Vrooli-Local-Session", tc.local)
		req.Header.Set("Cf-Access-Jwt-Assertion", "assertion")
		WithCloudCaller(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			proof, _ := r.Context().Value(cloudCallerKey{}).(http.Header)
			if len(proof) != 1 || proof.Get(tc.want) != req.Header.Get(tc.want) {
				t.Fatalf("source=%v expected only %s", tc.source, tc.want)
			}
			for _, origin := range []string{"http://user@127.0.0.1", "http://[::1]?query", "http://127.0.0.1#fragment", "http://192.0.2.1"} {
				if _, ok := cloudOperatorClient(r.Context(), origin, http.DefaultClient); ok {
					t.Fatalf("accepted invalid owner origin %q", origin)
				}
			}
		})).ServeHTTP(httptest.NewRecorder(), req)
	}
}

func TestInventoryForwardsVerifiedOperatorOnlyToLocalCloud(t *testing.T) {
	actor := identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Source: identity.SourcePersonalLocal, Verified: true}
	ctx := identity.WithPrincipal(t.Context(), actor)
	for _, path := range []string{"/api/v1/cloud/deployments", "/api/v1/website", "/api/v1/cloud/deployments/other"} {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		req.Header.Set("X-Vrooli-Local-Session", "proof")
		WithCloudCaller(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_, ok := cloudOperatorClient(r.Context(), "http://127.0.0.1:9999", http.DefaultClient)
			if ok != (path == "/api/v1/cloud/deployments") {
				t.Errorf("caller forwarding for %s = %v", path, ok)
			}
			if _, ok := cloudOperatorClient(r.Context(), "https://site.example", http.DefaultClient); ok {
				t.Fatal("public site received owner proof")
			}
		})).ServeHTTP(httptest.NewRecorder(), req)
	}
}
