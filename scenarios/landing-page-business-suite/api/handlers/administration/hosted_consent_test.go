package administration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"landing-page-business-suite-api/internal/nativegrants"
)

type consentFixture struct {
	req       nativegrants.HostedRequest
	decisions []bool
}

func (f *consentFixture) ReviewHosted(_ context.Context, id string) (nativegrants.HostedRequest, error) {
	if id != f.req.ID {
		return nativegrants.HostedRequest{}, nativegrants.ErrRejected
	}
	return f.req, nil
}
func (f *consentFixture) DecideHosted(_ context.Context, req nativegrants.HostedRequest, user, session string, approve bool) error {
	if req != f.req || user != "customer" || session != "website-session" {
		return nativegrants.ErrRejected
	}
	f.decisions = append(f.decisions, approve)
	return nil
}

func TestHostedConsentBindsReviewToCurrentAccountAndDestination(t *testing.T) {
	user, session := "customer", "website-session"
	fixture := &consentFixture{req: nativegrants.HostedRequest{ID: strings.Repeat("a", 43), ExpiresAt: time.Now().Add(time.Minute), HostedBinding: nativegrants.HostedBinding{Client: "web-console", Tenant: "tenant", Installation: "machine", Principal: "owner", Workspace: "local", Scope: "account:read"}}}
	handler := HostedConsent(UserAuthDependencies{
		UserID: func(context.Context) string { return user }, SessionID: func(context.Context) string { return session },
		WriteError: func(w http.ResponseWriter, status int, _, _ string) { w.WriteHeader(status) },
	}, fixture, func(context.Context) string { return "owner@example.test" })
	send := func(action, revision, extra string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/auth/hosted/consent", strings.NewReader(`{"request_id":"`+fixture.req.ID+`","action":"`+action+`","revision":"`+revision+`"`+extra+`}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s got %d want %d", action, w.Code, want)
		}
		return w.Body.String()
	}
	body := send("review", "", "", 200)
	var view hostedReview
	if json.Unmarshal([]byte(body), &view) != nil || view.Account != "owner@example.test" || view.Installation != "machine" || view.Scope != "account:read" || view.Revision == "" || strings.Contains(body, session) {
		t.Fatal("incorrect consent view")
	}
	send("approve", "", "", 409)
	send("approve", view.Revision, `,"subject":"other"`, 400)
	session = ""
	send("approve", view.Revision, "", 401)
	session = "switched"
	send("approve", view.Revision, "", 409)
	session = "website-session"
	user = "other"
	send("approve", view.Revision, "", 409)
	user = "customer"
	fixture.req.Workspace = "other"
	send("approve", view.Revision, "", 409)
	fixture.req.Workspace = "local"
	if len(fixture.decisions) != 0 {
		t.Fatal("stale review caused decision")
	}
	send("deny", view.Revision, "", 204)
	send("approve", view.Revision, "", 204)
	if len(fixture.decisions) != 2 || fixture.decisions[0] || !fixture.decisions[1] {
		t.Fatal("incorrect decision")
	}
}
