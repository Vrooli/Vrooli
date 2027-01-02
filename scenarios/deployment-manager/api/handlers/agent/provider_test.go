package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"deployment-manager/internal/authz"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
)

func TestOperatorProviderLinks(t *testing.T) {
	auth := authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("test-session", authz.ReadCapability, authz.WriteCapability)}}
	base := "https://vault.example"
	o := owner{vault: func(r *http.Request) (string, error) { return base, nil }, resolve: func(context.Context, string) (string, error) { t.Fatal("unexpected API call"); return "", nil }}
	router := mux.NewRouter()
	o.register(router)
	get := func(shop string, status int) providerLinks {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/agent/provider/"+shop, nil)
		r.RemoteAddr = "127.0.0.1:8765"
		if status != 403 {
			r.Header.Set("X-Vrooli-Local-Session", "test-session")
		}
		w := httptest.NewRecorder()
		authn.Middleware(auth)(router).ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var got providerLinks
		if status == 200 && json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatal(w.Body)
		}
		return got
	}
	get("play", 403)
	get("linux", 400)
	get("mas", 400)
	for shop, account := range map[string]string{"play": "Google Play Console", "win": "Partner Center", "mac": "Apple Developer Program", "ios": "Apple Developer Program"} {
		got := get(shop, 200)
		if got.Account != account || !strings.HasPrefix(got.URL, "https://") || got.Vault != base+"/vault" || got.Devices != base+"/settings" {
			t.Fatal(got)
		}
	}
	base = "https://private@vault.example"
	got := get("play", 200)
	if got.Vault != "" || got.Devices != "" || got.URL != "https://play.google.com/console/" {
		t.Fatal(got)
	}
}
