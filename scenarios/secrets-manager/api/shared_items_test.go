package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/gorilla/mux"
)

func TestSharedItemsDiscovery(t *testing.T) {
	withPolicyMode(t, &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeStrict}, source: "settings"})
	t.Setenv("SECRETS_MANAGER_WORKSPACE_ID", "local")
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	for _, backend := range []string{"memory", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			ctx := t.Context()
			p := newPasswordManager(nil)
			if backend == "sqlite" {
				p = newPasswordManager(openDesktopTestDatabase(t))
				if _, err := p.ensureVault(ctx, "local", "personal"); err != nil {
					t.Fatal(err)
				}
				if err := p.lock(ctx, "local", "personal", false); err != nil {
					t.Fatal(err)
				}
			}
			newLogin(t, p, "Private", createItemInput{})
			newLogin(t, p, "Limited", createItemInput{Who: itemWhoSomeAgents})
			trashed := newLogin(t, p, "Trashed", createItemInput{Who: itemWhoEveryAgent})
			if err := p.setTrashed(ctx, "local", "personal", trashed.ID, true); err != nil {
				t.Fatal(err)
			}
			shared := newLogin(t, p, "Visible", createItemInput{Who: itemWhoEveryAgent, Username: "private-user", URI: "https://private.example", Folder: "private-folder", Tags: []string{"private-tag"}, Fields: map[string]string{"password": "private-value"}})
			if err := p.lock(ctx, "local", "personal", true); err != nil {
				t.Fatal(err)
			}
			router := mux.NewRouter()
			(&passwordManagerHandlers{manager: p}).RegisterRoutes(router.PathPrefix("/api/v1").Subrouter())
			api := ownerAuthBoundary(router, nil, nil, p)
			private := privateAPI(p.db, p, router)
			check := func(handler http.Handler, want []map[string]string) {
				t.Helper()
				req := httptest.NewRequest("GET", "/api/v1/shared/items?include_trashed=true&vault=other", nil)
				req.Header.Set("X-Workspace-ID", "other")
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				var body map[string][]map[string]string
				if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &body) != nil || !reflect.DeepEqual(body, map[string][]map[string]string{"items": want}) {
					t.Fatalf("unexpected discovery %d %s", w.Code, w.Body)
				}
			}
			for _, handler := range []http.Handler{api, private} {
				check(handler, []map[string]string{{"id": shared.ID, "name": "Visible", "type": "login", "who": "every_agent"}})
				for _, target := range []string{"/api/v1/shared/items/" + shared.ID, "/api/v1/vaults/personal/items"} {
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, httptest.NewRequest("GET", target, nil))
					if w.Code < 400 {
						t.Fatalf("anonymous access to %s", target)
					}
				}
			}
			if _, err := p.setItemWho(ctx, "local", "personal", "owner-a", shared.ID, itemWhoOnlyMe); err != nil {
				t.Fatal(err)
			}
			check(api, []map[string]string{})
		})
	}
}

func TestSharedItemsBoundary(t *testing.T) {
	for _, method := range []string{"POST", "DELETE", "PUT", "PATCH", "HEAD"} {
		if publicRoute(httptest.NewRequest(method, "/api/v1/shared/items", nil)) {
			t.Errorf("public %s", method)
		}
	}
	if code, reached := boundaryStatus(t, nil, "GET", "/api/v1/shared/items", true); reached || code != 503 {
		t.Fatalf("unpinned discovery %d reached=%v", code, reached)
	}
}
