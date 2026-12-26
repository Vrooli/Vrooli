package office

import (
	"database/sql"
	listinghandler "deployment-manager/handlers/listing"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/office"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/shops"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAskMeStopsDelegatedPriceEdit(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(office.Schema() + shops.Schema() + shopper.Schema() + listing.Schema())
	require.NoError(t, err)
	s := office.New(db, nil)
	r := mux.NewRouter()
	Register(r, s)
	listinghandler.New(listing.New(db)).WithPermissions(s.Permit).RegisterRoutes(r)
	operator := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true, Scopes: []string{authz.WriteCapability, authz.ReadCapability}}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Scopes: operator.Scopes, Grant: &identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{"deployment.manage"}, Targets: []string{"deployment-manager:*"}, ExpiresAt: time.Now().Add(time.Hour)}}
	call := func(p identity.Principal, path, body string, want int) {
		req := httptest.NewRequest("PUT", "/api/v1/"+path, strings.NewReader(body))
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, want, rec.Code, rec.Body.String())
	}
	const rule = `{"kind":"rule","id":"price","value":"go","revision":0}`
	const draft = `{"app":"hidden-fixture","price":{"monthly_cents":600}}`
	call(agent, "office", rule, 403)
	call(agent, "shops/listing", draft, 403)
	call(operator, "office", rule, 200)
	call(agent, "shops/listing", draft, 200)
	call(operator, "office", `{"kind":"rule","id":"price","value":"ask","revision":1}`, 200)
	call(agent, "shops/listing", `{"app":"hidden-fixture","revision":1,"price":{"monthly_cents":800}}`, 403)
	call(agent, "shops/listing", `{"app":"hidden-fixture","revision":1,"facts":{"test":{"source":"operator","value":"yes"}}}`, 403)
	d, err := listing.New(db).Get(t.Context(), "hidden-fixture")
	require.NoError(t, err)
	require.Equal(t, 600, d.Price.MonthlyCents)
}
