package signin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

type cookieProviderStub struct {
	seenAuthorization string
}

func (p *cookieProviderStub) Source() identity.AuthSource {
	return identity.SourceScenarioAuthenticator
}

func (p *cookieProviderStub) VerifyRequest(_ context.Context, req *http.Request) (identity.Principal, error) {
	p.seenAuthorization = req.Header.Get("Authorization")
	return identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Source: identity.SourceScenarioAuthenticator}, nil
}

func TestOnboardingScenarioCookieProviderUsesSameOriginCookie(t *testing.T) {
	stub := &cookieProviderStub{}
	provider := cookieProvider{provider: stub}
	req := httptest.NewRequest(http.MethodPost, "/credentials", nil)
	req.AddCookie(&http.Cookie{Name: accessTokenCookie, Value: "signed-token"})

	principal, err := provider.VerifyRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("VerifyRequest() error = %v", err)
	}
	if !principal.IsHuman() {
		t.Fatalf("principal = %#v, want verified human", principal)
	}
	if got, want := stub.seenAuthorization, "Bearer signed-token"; got != want {
		t.Fatalf("Authorization = %q, want %q", got, want)
	}
}

func TestOnboardingAuthProvidersWrapsOnlyScenarioAuthenticator(t *testing.T) {
	scenario := &cookieProviderStub{}
	other := authn.Provider(fakeProvider{source: identity.SourceCloudflareAccess})
	providers := withCookies([]authn.Provider{scenario, other})

	if _, ok := providers[0].(cookieProvider); !ok {
		t.Fatalf("scenario provider type = %T, want onboardingScenarioCookieProvider", providers[0])
	}
	if providers[1] != other {
		t.Fatalf("non-scenario provider was replaced")
	}
}

func TestOwnerRelayUsesOnlyTheSessionThatSignedInHere(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/receipt", nil)
	req.AddCookie(&http.Cookie{Name: accessTokenCookie, Value: "onboarding-owner"})
	req.AddCookie(&http.Cookie{Name: "unrelated", Value: "private"})
	if ForOwnerRelay(req) != req {
		t.Fatal("an unverified request must not pick up an installation identity")
	}
	for _, source := range []identity.AuthSource{identity.SourceCloudflareAccess, identity.SourcePersonalLocal, identity.SourceScenarioAuthenticator} {
		p := identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Source: source}
		in := req.WithContext(identity.WithPrincipal(req.Context(), p))
		got := ForOwnerRelay(in)
		if source != identity.SourceScenarioAuthenticator {
			if got != in {
				t.Fatal("the browser cookie would have changed the accepted proof", source)
			}
			continue
		}
		if got.Header.Get("Authorization") != "Bearer onboarding-owner" || got.Header.Get("Cookie") != "" || in.Header.Get("Authorization") != "" {
			t.Fatal("forward just the owner's sign-in without changing the original request")
		}
		in.Header.Set("Authorization", "Bearer given")
		if ForOwnerRelay(in) != in {
			t.Fatal("a supplied bearer must take precedence over a cookie")
		}
	}
}

type fakeProvider struct{ source identity.AuthSource }

func (p fakeProvider) Source() identity.AuthSource { return p.source }
func (p fakeProvider) VerifyRequest(context.Context, *http.Request) (identity.Principal, error) {
	return identity.Principal{}, identity.NewFailure(identity.FailureMissing, p.source)
}
