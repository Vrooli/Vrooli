package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/provenance"
)

// The remote browser surfaces are owner-driven. A request that also carries a
// forwarded agent identity must not be read as a third-party agent approval, or
// the owner's own browser call is refused by the human gate. Non-browser paths
// keep their provenance so agent identity still travels where it is meant to.
func TestOwnerDrivenBrowserSurfaceClearsForwardedAgentProvenance(t *testing.T) {
	for _, tc := range []struct {
		path      string
		wantAgent bool
	}{
		{"/api/v1/browser/pane/sessions", false},
		{"/api/v1/browser/hosts/request", false},
		{"/api/v1/browser/targets", false},
		{"/api/v1/device/targets/android-a01/ready", false},
		{"/api/v1/workspace/sessions/wc-1/target", false},
		{"/api/v1/workspace/sessions/wc-1", true},
		{"/api/v1/sessions", true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			var seen provenance.Provenance
			handler := ownerDrivenBrowserSurface(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				seen = provenance.FromContext(r.Context())
			}))
			req := httptest.NewRequest(http.MethodPost, tc.path, nil)
			req = req.WithContext(provenance.NewContext(req.Context(), provenance.Provenance{
				Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run-1",
			}))
			handler.ServeHTTP(httptest.NewRecorder(), req)
			if seen.IsAgent() != tc.wantAgent {
				t.Fatalf("agent provenance after middleware = %t, want %t", seen.IsAgent(), tc.wantAgent)
			}
		})
	}
}
