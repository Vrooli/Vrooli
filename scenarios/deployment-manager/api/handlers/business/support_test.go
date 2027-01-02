package business

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"deployment-manager/internal/authz"
	"deployment-manager/internal/business"
	"deployment-manager/internal/testutil"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func TestSupportProofBelongsToTheOriginalMessage(t *testing.T) {
	db := testutil.OpenSQLite(t)
	_, err := db.Exec(business.Schema())
	require.NoError(t, err)
	catalog, err := ramp.Shops()
	require.NoError(t, err)
	state := "failed"
	read := func(_ context.Context, app, shop string, ids []string) ([]shared.SupportWalk, error) {
		if state == "offline" {
			return nil, errors.New("private diagnostic")
		}
		if app != "a" || shop != "website" || ids != nil && (len(ids) != 1 || ids[0] != "walk") {
			return []shared.SupportWalk{}, nil
		}
		return []shared.SupportWalk{{WalkID: "walk", Shop: shop, Step: "opens", Version: "1", State: state}}, nil
	}
	r := mux.NewRouter()
	Handler{Inbox: business.NewInbox(db, catalog, read)}.RegisterRoutes(r)
	call := func(method, path, body string, status int) string {
		t.Helper()
		req := operator(httptest.NewRequest(method, "/api/v1/business/people"+path, strings.NewReader(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	picker := "/repairs?app=a&shop=Your+website"
	require.Contains(t, call("GET", picker, "", 200), `"walk_id":"walk"`)
	require.JSONEq(t, `{"walks":[]}`, call("GET", "/repairs?app=a&shop=linux", "", 200))
	call("GET", "/repairs?app=a&shop=site", "", 400)
	item := `{"app":"a","shop":"Your website","key":"one","kind":"Review","body":"Cannot open"}`
	call("POST", "", item, 200)
	const save = `{"app":"a","id":1,"revision":1,"draft":"Checking","link_walk_id":"walk"}`
	call("PUT", "", strings.Replace(save, "walk\"}", "different\"}", 1), 400)
	call("PUT", "", `{"app":"a","id":1,"revision":1,"draft":"ok","repair":{"state":"passed"}}`, 400)
	req := httptest.NewRequest("PUT", "/api/v1/business/people", strings.NewReader(save))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Verified: true, Kind: identity.ActorAgent, Subject: "worker", Scopes: []string{authz.WriteCapability}}))
	denied := httptest.NewRecorder()
	r.ServeHTTP(denied, req)
	require.Equal(t, http.StatusForbidden, denied.Code)
	call("PUT", "", save, 200)
	call("PUT", "", save, 409)
	call("POST", "", item, 200)
	require.Contains(t, call("GET", "", "", 200), `"state":"failed"`)
	state = "passed"
	current := call("GET", "", "", 200)
	require.Contains(t, current, `"state":"passed"`)
	require.Contains(t, current, `"answered":false`)
	state = "offline"
	current = call("GET", "", "", 200)
	require.Contains(t, current, `"repair_walk_id":"walk"`)
	require.NotContains(t, current, `"repair":`)
	require.NotContains(t, call("GET", picker, "", 503), "private diagnostic")
	call("PUT", "", `{"app":"a","id":1,"revision":2,"draft":"Checking","link_walk_id":""}`, 200)
	require.NotContains(t, call("GET", "", "", 200), "repair_walk_id")
	state = "failed"
	call("POST", "", `{"app":"a","shop":"Linux","key":"two","kind":"Request","body":"Help"}`, 200)
	call("PUT", "", `{"app":"a","id":2,"revision":1,"draft":"Checking","shop":"website","link_walk_id":"walk"}`, 400)
	call("POST", "", `{"app":"a","shop":"website","key":"three","kind":"Refund","body":"Help","due":"2027-01-01T00:00:00Z"}`, 200)
	call("PUT", "", `{"app":"a","id":3,"revision":1,"draft":"Checking","kind":"Review","link_walk_id":"walk"}`, 400)
}
