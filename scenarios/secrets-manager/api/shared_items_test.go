package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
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
			newLogin(t, p, "Private", createItemInput{Who: itemWhoOnlyMe})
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
				var body struct {
					Items       []map[string]string `json:"items"`
					Credentials []map[string]any    `json:"credentials"`
				}
				if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &body) != nil || !reflect.DeepEqual(body.Items, want) {
					t.Fatalf("unexpected discovery %d %s", w.Code, w.Body)
				}
				// This test wires no host resolver, so the metadata inventory stays
				// empty and the personal-vault projection is unchanged.
				if len(body.Credentials) != 0 {
					t.Fatalf("unexpected credential inventory without a host resolver: %s", w.Body)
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

// The tunnel serves the same app on the same origin, so its discovery surface
// must return the identical host credential inventory. The private vault starts
// in strict (locked) mode, where the inventory is still visible as metadata.
func TestPrivateVaultSharedItemsShowHostCredentialInventory(t *testing.T) {
	withPolicyMode(t, &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeStrict}, source: "settings"})
	t.Setenv("SECRETS_MANAGER_WORKSPACE_ID", "local")
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	p := newPasswordManager(nil)
	stub := []projectCredential{
		{Identity: "vrooli/production-vps", Field: "root-password", Label: "Production VPS root password", Configured: true, State: "configured", Provider: "encrypted-file (host-bound/tpm2)"},
	}
	handlers := &passwordManagerHandlers{manager: p, hostCredentials: func(context.Context) ([]projectCredential, error) { return stub, nil }}
	router := mux.NewRouter()
	handlers.RegisterRoutes(router.PathPrefix("/api/v1").Subrouter())
	private := privateAPI(p.db, p, router)

	// A browser (or the tunnel) fetches the inventory anonymously; the UI never
	// attaches the owner token to this public discovery route.
	request := httptest.NewRequest(http.MethodGet, "/api/v1/shared/items", nil)
	request.Header.Set("X-Workspace-ID", "local")
	w := httptest.NewRecorder()
	private.ServeHTTP(w, request)
	if w.Code != http.StatusOK {
		t.Fatalf("private discovery status %d: %s", w.Code, w.Body)
	}
	var body struct {
		Credentials []struct {
			Identity string `json:"identity"`
		} `json:"credentials"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Credentials) != 1 || body.Credentials[0].Identity != "vrooli/production-vps" {
		t.Fatalf("private vault must expose the metadata-only host credential inventory: %s", w.Body)
	}
}

// The public discovery surface returns whatever the host inventory resolver
// yields. A stub resolver keeps the test independent of the machine authority
// and proves the handler passes rows through unchanged.
func TestSharedItemsExposesCredentialInventoryMetadataOnly(t *testing.T) {
	withPolicyMode(t, &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeOpen}, source: "settings"})
	t.Setenv("SECRETS_MANAGER_WORKSPACE_ID", "local")
	p := newPasswordManager(nil)
	stub := []projectCredential{
		{Identity: "vrooli/production-vps", Field: "root-password", Label: "Production VPS root password", Configured: true, State: "configured", Provider: "encrypted-file (host-bound/tpm2)"},
		{Identity: "vrooli/compute-manager", Field: "digitalocean-api-token", Label: "DigitalOcean token", Configured: false, State: "missing", Provider: "encrypted-file (host-bound/tpm2)"},
	}
	handlers := &passwordManagerHandlers{manager: p, hostCredentials: func(context.Context) ([]projectCredential, error) { return stub, nil }}
	router := mux.NewRouter()
	handlers.RegisterRoutes(router.PathPrefix("/api/v1").Subrouter())
	api := ownerAuthBoundary(router, nil, nil, p)
	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/shared/items", nil))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var body struct {
		Items       []map[string]string `json:"items"`
		Credentials []struct {
			Identity   string `json:"identity"`
			Field      string `json:"field"`
			Configured bool   `json:"configured"`
			Provider   string `json:"provider"`
			State      string `json:"state"`
		} `json:"credentials"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Credentials) != 2 {
		t.Fatalf("expected 2 credentials, got %d: %s", len(body.Credentials), w.Body)
	}
	if body.Credentials[0].Identity != "vrooli/production-vps" || !body.Credentials[0].Configured || body.Credentials[0].State != "configured" {
		t.Fatalf("configured row wrong: %s", w.Body)
	}
	if body.Credentials[1].Configured || body.Credentials[1].State != "missing" {
		t.Fatalf("missing row wrong: %s", w.Body)
	}
	if strings.Contains(w.Body.String(), "must-never-render") {
		t.Fatal("credential value leaked")
	}
}
