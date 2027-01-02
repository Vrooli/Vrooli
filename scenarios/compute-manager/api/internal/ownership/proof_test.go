package ownership

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/identity"
)

func TestOnlyTheOwnersOwnSignInIsKept(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	service := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorService, Verified: true, Subject: "service:deployment-manager", Source: identity.SourceScenarioAuthenticator})
	for name, c := range map[string]struct {
		who  context.Context
		want string
	}{
		"the owner's password":      {signedIn("owner", "pwd"), "Bearer theirs"},
		"an account without a role": {signedIn("user", "pwd"), ""},
		"a sign-in without one":     {signedIn("owner", "token"), ""},
		"the tunnel's proof":        {person(identity.SourceCloudflareAccess, OwnerCapability, true), ""},
		"the packaged app":          {person(identity.SourcePersonalLocal, OwnerCapability, true), ""},
		"an agent":                  {agent(signedIn("owner", "pwd"), "verified"), ""},
		"another app":               {service, ""},
		"nobody":                    {context.Background(), ""},
	} {
		kept := "never asked"
		r := httptest.NewRequest("POST", "/", nil).WithContext(c.who)
		r.Header.Set("Authorization", "Bearer theirs")
		KeepProof(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { kept = Proof(r.Context()) })).ServeHTTP(httptest.NewRecorder(), r)
		if kept != c.want {
			t.Errorf("%s: %q", name, kept)
		}
	}
}
