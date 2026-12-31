package agentpolicy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

func TestAReviewCannotWidenTheRetryingRunsGrant(t *testing.T) {
	_, h := fixture(t, `{"a_app":"ask"}`)
	submit := func(operation string) *httptest.ResponseRecorder {
		r := request("run", "POST", deliveryRoute, deliveryBody)
		p := provenance.FromContext(r.Context())
		p.Scopes = []string{"brand-manager:destructive"}
		p.Grant = &identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{operation}, Targets: []string{"brand-manager:api/v1/delivery"}, ExpiresAt: time.Now().Add(time.Minute)}
		return response(h, r.WithContext(provenance.NewContext(r.Context(), p)))
	}
	id := reviewID(t, submit("branding.deliver"))
	require.Equal(t, 200, call(h, "", "POST", requests+"/"+id+"/allow", "{}").Code)
	refused := submit("branding.edit")
	assertProblem(t, refused, 403, "permission_denied")
	require.Contains(t, refused.Body.String(), "branding.deliver")
	require.Equal(t, 204, submit("branding.deliver").Code)
}

type unavailableAuthority struct{}

func (unavailableAuthority) AuthorizeOperation(context.Context, identity.Principal, string, string, string) error {
	return fmt.Errorf("private authority diagnostics: %w", authn.ErrCannotDecide)
}

func TestAuthorityOutageCannotCreateALocalReview(t *testing.T) {
	_, h := fixture(t, `{"a_app":"ask"}`)
	r := request("run", "POST", deliveryRoute, deliveryBody)
	r = r.WithContext(authn.WithRequestOperationAuthority(r.Context(), unavailableAuthority{}))
	w := response(h, r)
	assertProblem(t, w, 503, "authorization_unavailable")
	require.NotContains(t, w.Body.String(), "private authority")
	require.Empty(t, pendingReviews(t, h))
}

func TestOnlyOperatorCanRecordDecisions(t *testing.T) {
	_, h := fixture(t, `{"a_read":"ask"}`)
	id := reviewID(t, call(h, "run", "GET", libraryRoute, ""))
	for _, p := range []identity.Principal{
		{Kind: identity.ActorAgent, Verified: true, Subject: "run"},
		{Kind: identity.ActorService, Verified: true, Subject: "svc"},
		{Kind: identity.ActorHuman, Verified: true, Subject: "owner", ExpiresAt: time.Now().Add(-time.Minute)},
	} {
		for _, op := range []struct{ method, url string }{{http.MethodGet, requests}, {http.MethodPost, requests + "/" + id + "/allow"}} {
			r := request("", op.method, op.url, "{}")
			r = r.WithContext(identity.WithPrincipal(r.Context(), p))
			assertProblem(t, response(h, r), 403, "permission_denied")
		}
	}
	require.Len(t, pendingReviews(t, h), 1)
}

func TestBoundedServiceCannotFallBackToOperatorPrivileges(t *testing.T) {
	_, h := fixture(t, `{}`)
	r := request("", "POST", deliveryRoute, deliveryBody)
	ctx := identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorService, Verified: true, Subject: "svc"})
	r = r.WithContext(authn.WithRequestOperationAuthority(ctx, unavailableAuthority{}))
	assertProblem(t, response(h, r), 503, "authorization_unavailable")
}
