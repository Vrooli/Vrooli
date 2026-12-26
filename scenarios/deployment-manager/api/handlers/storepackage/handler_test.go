package storepackage

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"deployment-manager/internal/authz"
	"deployment-manager/internal/storepackage"
	"deployment-manager/internal/testutil"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

func TestLocalReports(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(storepackage.Schema()); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	New(db).RegisterRoutes(router)
	call := func(method, shop, query, body string, want int, scope string) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/shops/"+shop+"/packages?app=hidden"+query, strings.NewReader(body))
		if scope != "" {
			req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Scopes: []string{scope}}))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s expected %d, got %d %s", method, shop, want, w.Code, w.Body)
		}
		return w.Body.String()
	}
	const win = `{"schema":"vrooli.desktop-package.v1","app":"hidden","shop":"win","version":"1.2.3","file":"package.msix","bytes":40,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","identity":"Publisher.App","architecture":"x64","checks":["pe_x64","store_assets","makeappx"],"status":"local_only","created_at":"2026-01-01T00:00:00Z"}`
	const mac = `{"schema":"vrooli.desktop-package.v1","app":"hidden","shop":"mac","version":"1.2.3","file":"package.zip","bytes":50,"sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","identity":"example.app","architecture":"arm64","checks":["bundle_identity","arm64","developer_id","hardened_runtime","stapled","gatekeeper"],"status":"local_only","created_at":"2026-01-01T00:00:00Z"}`
	const version = "&version=1.2.3"
	call("GET", "win", "", "", 403, "")
	call("POST", "win", version, win, 403, authz.ReadCapability)
	for _, bad := range []string{
		win + win,
		strings.Replace(win, "local_only", "open", 1),
		strings.Replace(win, "hidden", "other", 1),
		strings.Replace(win, "package.msix", "../a.msix", 1),
		strings.Replace(win, "makeappx", "other", 1),
		strings.Replace(win, "1.2.3", "1.2.4", 1),
		strings.Replace(win, "aaaa", "zzzz", 1),
		strings.Replace(win, "{", `{"published":true,`, 1),
		mac,
	} {
		call("POST", "win", version, bad, 400, authz.WriteCapability)
	}
	call("POST", "mac", version, strings.Replace(mac, `"stapled",`, "", 1), 400, authz.WriteCapability)
	for shop, body := range map[string]string{"win": win, "mac": mac} {
		for i := 0; i < 2; i++ {
			call("POST", shop, version, body, 200, authz.WriteCapability)
		}
		got := call("GET", shop, "", "", 200, authz.ReadCapability)
		var r storepackage.Receipt
		if json.Unmarshal([]byte(got), &r) != nil || r.Shop != shop || r.Status != "local_only" {
			t.Fatal(got)
		}
		if !strings.Contains(call("GET", shop, "&version=2.0.0", "", 200, authz.ReadCapability), "unverified") {
			t.Fatal("different version inherited receipt")
		}
	}
	call("POST", "win", version, strings.Replace(win, "40", "41", 1), 409, authz.WriteCapability)
	var n int
	if err := db.QueryRow("SELECT count(*) FROM shop_packages").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}

	refused := strings.NewReplacer("package.zip", "main-executable", "local_only", "gatekeeper_refused", `,"stapled","gatekeeper"`, "", "bbbb", "cccc", "01T00", "01T02").Replace(mac)
	for _, bad := range []string{strings.Replace(refused, "main-executable", "package.zip", 1), strings.Replace(refused, "gatekeeper_refused", "local_only", 1), strings.Replace(refused, "hardened_runtime", "gatekeeper", 1), strings.Replace(win, "local_only", "gatekeeper_refused", 1)} {
		call("POST", "mac", version, bad, 400, authz.WriteCapability)
	}
	call("POST", "mac", version, refused, 200, authz.WriteCapability)
	call("POST", "mac", version, refused, 200, authz.WriteCapability)
	// Import order cannot turn a rejection into a successful recheck.
	call("POST", "mac", version, strings.ReplaceAll(mac, "bbbb", "dddd"), 200, authz.WriteCapability)
	if got := call("GET", "mac", version, "", 200, authz.ReadCapability); !strings.Contains(got, "gatekeeper_refused") {
		t.Fatal(got)
	}
	call("POST", "mac", version, strings.NewReplacer("bbbb", "eeee", "01T00", "01T03").Replace(mac), 200, authz.WriteCapability)
	if got := call("GET", "mac", version, "", 200, authz.ReadCapability); !strings.Contains(got, "local_only") {
		t.Fatal(got)
	}

	again := strings.NewReplacer("01T02", "01T04", `"hardened_runtime"`, `"hardened_runtime","stapled"`).Replace(refused)
	call("POST", "mac", version, again, 200, authz.WriteCapability)
	call("POST", "mac", version, refused, 409, authz.WriteCapability)
	if got := call("GET", "mac", version, "", 200, authz.ReadCapability); !strings.Contains(got, "gatekeeper_refused") || !strings.Contains(got, "stapled") {
		t.Fatal(got)
	}
}
