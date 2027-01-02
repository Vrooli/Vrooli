package storepackage

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"deployment-manager/internal/authz"
	"deployment-manager/internal/storepackage"
	"deployment-manager/internal/testutil"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

func TestOperatorStoreHistory(t *testing.T) {
	db := testutil.OpenSQLite(t)
	_, err := db.Exec(storepackage.Schema() + `
 CREATE TABLE profiles(id TEXT PRIMARY KEY, scenario TEXT);
 INSERT INTO profiles VALUES('p','clock'),('other','clock'),('alien','calendar');`)
	require.NoError(t, err)
	router := mux.NewRouter()
	New(db).RegisterRoutes(router)
	owner := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "private-owner", Scopes: []string{authz.ReadCapability, authz.WriteCapability}}
	reader := owner
	reader.Scopes = []string{authz.ReadCapability}
	agent := owner
	agent.Kind = identity.ActorAgent
	fallback := owner
	fallback.Source = identity.SourceUIFailOpen
	call := func(actor identity.Principal, path, body string, status int) string {
		t.Helper()
		method := http.MethodGet
		if body != "" {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, "/api/v1/shops/submissions"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(identity.WithPrincipal(req.Context(), actor))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.NotContains(t, w.Body.String(), owner.Subject)
		return w.Body.String()
	}
	const q = "?app=clock&profile=p&shop=ios"
	const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const post = `{"expected_revision":0,"app":"clock","profile":"p","shop":"ios","version":"1.2.3","digest":"` + digest + `","reference":"build.23","stage":"in_review","follow_up":"2027-01-01"}`
	call(identity.Principal{}, q, "", 403)
	for _, actor := range []identity.Principal{reader, agent, fallback, {}} {
		call(actor, "", post, 403)
	}
	for old, next := range map[string]string{
		"2027-01-01": "2026-02-29", "ios": "chrome", "clock": "calendar", `"p"`: `"alien"`, "in_review": "open", "build.23": "https://private.invalid", "1.2.3": "../v2", digest: "bad",
		`"expected_revision":0,`: "", `{`: `{"approved":true,`,
	} {
		call(owner, "", strings.Replace(post, old, next, 1), 400)
	}
	call(owner, "", post+post, 400)
	call(owner, "", strings.Replace(post, "in_review", "changes_requested", 1), 400)
	call(owner, q+"&shop=win", "", 400)
	call(owner, "", strings.Replace(post, "ios", "win", 1), 409)
	first := call(owner, "", post, 200)
	require.Contains(t, first, `"revision":1`)
	call(owner, "", post, 409)
	changes := strings.NewReplacer("in_review", "changes_requested", `"expected_revision":0`, `"expected_revision":1,"reason":"privacy"`).Replace(post)
	second := call(owner, "", changes, 200)
	require.JSONEq(t, "["+second+","+first+"]", call(reader, q, "", 200))
	require.JSONEq(t, "[]", call(owner, strings.Replace(q, "=p&", "=other&", 1), "", 200))
	require.JSONEq(t, "[]", call(owner, strings.Replace(q, "ios", "play", 1), "", 200))
	call(owner, strings.Replace(q, "=p&", "=alien&", 1), "", 400)
	var saved string
	require.NoError(t, db.QueryRow("SELECT actor FROM store_submissions WHERE revision=2").Scan(&saved))
	require.Equal(t, owner.Subject, saved)
	var rec storepackage.Record
	require.NoError(t, json.Unmarshal([]byte(second), &rec))
	require.Equal(t, "privacy", rec.Reason)
	require.False(t, rec.RecordedAt.IsZero())
}
