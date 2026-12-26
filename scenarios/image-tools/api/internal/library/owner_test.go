package library

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

func TestHomeBrowserAndTunnelOpenSameLibrary(t *testing.T) {
	for _, who := range []string{"", "tunnel-phone"} {
		req := httptest.NewRequest("GET", "/api/v1/library/libraries", nil)
		if who != "" {
			req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{
				Kind: identity.ActorHuman, Source: identity.SourceCloudflareAccess,
				Subject: who, Issuer: "example", Verified: true, Scopes: []string{"*"},
			}))
		}
		authn.UIAvailabilityFallback(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got, err := OwnerKey(r.Context(), ReadCapability)
			if got != "personal-local-owner" || err != nil {
				t.Fatalf("home via %q: owner %q, err %v", who, got, err)
			}
		})).ServeHTTP(httptest.NewRecorder(), req)
	}
}
