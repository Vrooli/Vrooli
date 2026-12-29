package storepackage

import (
	"context"
	"deployment-manager/codesigning"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/storepackage"
	"deployment-manager/internal/testutil"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSigningSelectionIsScopedAndCannotStoreKeyMaterial(t *testing.T) {
	db := testutil.OpenSQLite(t)
	_, err := db.Exec("CREATE TABLE profiles(id TEXT PRIMARY KEY, scenario TEXT); INSERT INTO profiles VALUES('p','clock'),('other','clock'),('wrong','calendar');" + storepackage.Schema())
	require.NoError(t, err)
	router := mux.NewRouter()
	New(db).RegisterRoutes(router)
	owner := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "private-owner", Scopes: []string{authz.ReadCapability, authz.WriteCapability}}
	reader := owner
	reader.Scopes = []string{authz.ReadCapability}
	call := func(actor identity.Principal, q, body string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "PUT"
		}
		req := httptest.NewRequest(method, "/api/v1/shops/signer?app=clock&"+q, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req.WithContext(identity.WithPrincipal(req.Context(), actor)))
		require.Equal(t, status, w.Code, w.Body.String())
		require.Empty(t, w.Header().Values("Set-Cookie"))
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.NotContains(t, w.Body.String(), owner.Subject)
		return w.Body.String()
	}
	const q = "profile=p&shop=play"
	report := `{"expected_revision":0,"fingerprint":"` + strings.Repeat("a", 64) + `"}`
	call(reader, q, report, 403)
	call(identity.Principal{}, q, "", 403)
	call(owner, "profile=wrong&shop=play", report, 400)
	call(owner, q+"&shop=ios", report, 400)
	call(owner, "profile=p&shop=mac", report, 400)
	for _, body := range []string{report + report, `{"expected_revision":0}`, `{"expected_revision":0,"fingerprint":"-----BEGIN PRIVATE KEY-----"}`, strings.Replace(report, "{", `{"key":"secret",`, 1)} {
		call(owner, q, body, 400)
	}
	first := call(owner, q, report, 200)
	require.JSONEq(t, first, call(reader, q, "", 200))
	require.Contains(t, first, `"revision":1`)
	call(owner, q, report, 409)
	require.Contains(t, call(reader, "profile=other&shop=play", "", 200), `"revision":0`)
	for _, shop := range []string{"win", "mas", "ios"} {
		call(owner, "profile=p&shop="+shop, report, 200)
	}
	cleared := call(owner, q, `{"expected_revision":1,"fingerprint":""}`, 200)
	require.Contains(t, cleared, `"revision":2`)
	require.Contains(t, cleared, `"fingerprint":""`)
	call(owner, q, report, 409)
}

type fakeLinux struct {
	config *codesigning.SigningConfig
	calls  int
}

func (f *fakeLinux) Get(context.Context, string) (*codesigning.SigningConfig, error) {
	return f.config, nil
}
func (f *fakeLinux) EnsureLinuxKey(_ context.Context, profile, app, name, email string) error {
	f.calls++
	f.config = &codesigning.SigningConfig{Enabled: true, Linux: &codesigning.LinuxSigningConfig{Managed: true, GPGKeyID: strings.Repeat("A", 40), GPGHomedir: "private-dir"}}
	return nil
}

func TestManagedLinuxIdentity(t *testing.T) {
	db := testutil.OpenSQLite(t)
	_, err := db.Exec("CREATE TABLE profiles(id TEXT PRIMARY KEY, scenario TEXT); INSERT INTO profiles VALUES('p','clock');" + storepackage.Schema())
	require.NoError(t, err)
	linux := &fakeLinux{}
	h := New(db)
	h.linux = linux
	router := mux.NewRouter()
	h.RegisterRoutes(router)
	owner := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "owner", Scopes: []string{authz.ReadCapability, authz.WriteCapability}}
	call := func(body string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "PUT"
		}
		req := httptest.NewRequest(method, "/api/v1/shops/signer?app=clock&profile=p&shop=linux", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req.WithContext(identity.WithPrincipal(req.Context(), owner)))
		require.Equal(t, status, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "private-dir")
		return w.Body.String()
	}
	const body = `{"name":"Clock","email":"publisher@example.com","confirm_managed_key":true}`
	call("", 200)
	call(strings.Replace(body, "true", "false", 1), 400)
	call(strings.Replace(body, "{", `{"force":true,`, 1), 400)
	owner.Kind = identity.ActorAgent
	call(body, 403)
	owner.Kind = identity.ActorHuman
	require.Zero(t, linux.calls)
	saved := call(body, 200)
	require.Contains(t, saved, strings.Repeat("A", 40))
	require.JSONEq(t, saved, call("", 200))
	call(body, 409)
	require.Equal(t, 1, linux.calls)
	linux.config.Linux.Managed = false
	call("", 409)
	call(body, 409)
	require.Equal(t, 1, linux.calls)
}
