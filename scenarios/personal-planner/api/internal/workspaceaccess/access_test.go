package workspaceaccess

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

func TestOwnerKeySeparatesProvidersAndExplicitBindings(t *testing.T) {
	const subject = "account-subject"
	native := identity.Principal{
		Kind: identity.ActorHuman, Verified: true, Subject: subject,
		Source: identity.SourceScenarioAuthenticator, Issuer: "scenario-authenticator",
	}
	cloudflare := identity.Principal{
		Kind: identity.ActorHuman, Verified: true, Subject: subject,
		Source: identity.SourceCloudflareAccess, Issuer: "https://access.example.test",
	}
	nativeKey, err := OwnerKey(identity.WithPrincipal(t.Context(), native))
	require.NoError(t, err)
	cloudflareKey, err := OwnerKey(identity.WithPrincipal(t.Context(), cloudflare))
	require.NoError(t, err)
	require.NotEqual(t, nativeKey, cloudflareKey)

	native.CanonicalSubject = subject
	cloudflare.CanonicalSubject = subject
	nativeBound, err := OwnerKey(identity.WithPrincipal(t.Context(), native))
	require.NoError(t, err)
	cloudflareBound, err := OwnerKey(identity.WithPrincipal(t.Context(), cloudflare))
	require.NoError(t, err)
	require.Equal(t, nativeBound, cloudflareBound)
	require.NotEqual(t, nativeBound, nativeKey)
	require.NotEqual(t, nativeBound, cloudflareKey)
}

func TestOwnerKeyRefusesAgentsAndStaleAuthentication(t *testing.T) {
	const subject = "account-subject"
	agent := identity.Principal{
		Kind: identity.ActorAgent, Verified: true, Subject: "run-id", Owner: subject,
		Source: identity.SourceAgentProvenance,
	}
	_, err := OwnerKey(identity.WithPrincipal(t.Context(), agent))
	require.ErrorIs(t, err, ErrPermissionDenied)

	human := identity.Principal{
		Kind: identity.ActorHuman, Verified: true, Subject: subject,
		Source: identity.SourceScenarioAuthenticator, Issuer: "scenario-authenticator",
	}
	conflicting := identity.WithStatus(identity.WithPrincipal(t.Context(), human), identity.Status{FailureClass: identity.FailureConflict})
	_, err = OwnerKey(conflicting)
	require.ErrorIs(t, err, ErrUnauthenticated)
}

func TestBrowserBoundaryKeepsAmbientAccessOffSharedAppRelay(t *testing.T) {
	for _, source := range []identity.AuthSource{identity.SourceCloudflareAccess, identity.SourceScenarioAuthenticator} {
		for _, test := range []struct {
			name    string
			headers map[string]string
			allowed bool
		}{
			{name: "hosted sibling relay", headers: map[string]string{"X-Forwarded-Host": "portal.example.test"}},
			{name: "direct browser", headers: map[string]string{"X-Forwarded-Host": "planner.example.test", "Sec-Fetch-Site": "same-origin"}, allowed: true},
			{name: "explicit resource proof", headers: map[string]string{"X-Forwarded-Host": "planner.example.test", "Authorization": "Bearer fixture"}, allowed: true},
		} {
			t.Run(string(source)+"/"+test.name, func(t *testing.T) {
				ctx := identity.WithPrincipal(t.Context(), identity.Principal{
					Kind: identity.ActorHuman, Subject: "verified-owner", Verified: true, Source: source,
				})
				request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
				for name, value := range test.headers {
					request.Header.Set(name, value)
				}
				handler := BrowserBoundary(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					_, err := OwnerKey(r.Context())
					if test.allowed {
						require.NoError(t, err)
					} else {
						require.ErrorIs(t, err, ErrUnauthenticated)
					}
				}))
				handler.ServeHTTP(httptest.NewRecorder(), request)
			})
		}
	}
}
