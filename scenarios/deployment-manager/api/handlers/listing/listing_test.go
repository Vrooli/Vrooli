package listing

import (
	"context"
	"database/sql"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/listing"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	_ "modernc.org/sqlite"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListingRouteRequiresWriteAndRejectsStaleOrMalformedDocuments(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(listing.Schema())
	require.NoError(t, err)
	router := mux.NewRouter()
	contacts := new(brokenContacts)
	New(listing.New(db)).WithWalks(contacts).RegisterRoutes(router)
	call := func(body string, authorized bool) int {
		req := httptest.NewRequest("PUT", "/api/v1/shops/listing", strings.NewReader(body))
		if authorized {
			req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Scopes: []string{authz.WriteCapability}}))
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code
	}
	const body = `{"app":"private-test","name":"Edited"}`
	require.Equal(t, 403, call(body, false))
	require.Equal(t, 400, call(body+"{}", true))
	require.Equal(t, 200, call(body, true))
	require.Equal(t, 409, call(body, true))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/shops/listing?app=private-test", nil))
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Body.String(), `"revision":1`)
	require.False(t, contacts.called)
	require.NotContains(t, rec.Body.String(), "contacts")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/shops/listing?app=private-test&view=editor", nil))
	require.True(t, contacts.called)
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Body.String(), `"contacts_error":true`)
}

type brokenContacts struct{ called bool }

func (p *brokenContacts) LatestContacts(context.Context, string) ([]ramp.WalkContacts, error) {
	p.called = true
	return nil, context.DeadlineExceeded
}
