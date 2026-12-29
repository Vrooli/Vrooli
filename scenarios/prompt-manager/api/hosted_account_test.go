package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentials "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/packages/credentialclient-go/hostedaccount/hostedtest"
)

type accountProvider struct{ principal identity.Principal }

func (p *accountProvider) Source() identity.AuthSource { return p.principal.Source }
func (p *accountProvider) VerifyRequest(context.Context, *http.Request) (identity.Principal, error) {
	return p.principal, nil
}

func TestHostedAccountMount(t *testing.T) {
	const origin = "https://prompt.example"
	t.Setenv("PROMPT_MANAGER_HOSTED_ORIGIN", origin)
	t.Setenv("PROMPT_MANAGER_HOSTED_ACCOUNT_SOURCE", "prompt-manager-one")
	t.Setenv("LPBS_URL", "https://issuer.example")
	vault, err := authority.OpenEncryptedFile(filepath.Join(t.TempDir(), "vault"), "fixture only")
	if err != nil {
		t.Fatal(err)
	}
	client, err := credentials.NewInProcess(credentials.InProcessOptions{Authority: vault})
	if err != nil {
		t.Fatal(err)
	}
	human := accountHuman()
	provider := &accountProvider{human}
	cfg := authn.Config{Providers: []authn.Provider{provider}}
	mount := func(config authn.Config) http.Handler {
		router := mux.NewRouter()
		mountHostedAccount(router.PathPrefix("/api/v1").Subrouter(), config, client)
		return authn.Middleware(config)(router)
	}
	request := func(handler http.Handler, workspace, from string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", origin+"/api/v1/auth/hosted/account", strings.NewReader(`{"action":"resume","workspace":"`+workspace+`"}`))
		r.Header.Set("Origin", from)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d %s, want %d", w.Code, w.Body, want)
		}
		if want == 200 && (strings.TrimSpace(w.Body.String()) != `{"status":"disconnected"}` || w.Header().Get("Cache-Control") != "no-store") {
			t.Fatalf("unexpected account view %v %s", w.Header(), w.Body)
		}
	}
	request(mount(authn.Config{}), "prompt-manager", origin, 404)
	handler := mount(cfg)
	request(handler, "prompt-manager", origin, 200)
	request(handler, "vega", origin, 403)
	request(handler, "prompt-manager", "https://other.example", 403)
	provider.principal.Scopes = []string{"prompt-manager:read"}
	request(handler, "prompt-manager", origin, 403)
	provider.principal = human
	provider.principal.Source = identity.SourceUIFailOpen
	request(handler, "prompt-manager", origin, 403)
	provider.principal = human
	for key, value := range map[string]string{"LPBS_URL": "http://issuer.example", "PROMPT_MANAGER_HOSTED_ORIGIN": origin + "/path", "PROMPT_MANAGER_HOSTED_ACCOUNT_SOURCE": "system-monitor-one"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			request(mount(cfg), "prompt-manager", origin, 404)
		})
	}
}

func accountHuman() identity.Principal {
	return identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "local", ExpiresAt: time.Now().Add(time.Hour), Scopes: []string{"prompt-manager:write"}}
}
func TestPromptManagerAccountInterop(t *testing.T) {
	t.Setenv("PROMPT_MANAGER_HOSTED_ACCOUNT_SOURCE", "prompt-manager-one")
	t.Setenv("PROMPT_MANAGER_HOSTED_ORIGIN", "https://prompt.example")
	hostedtest.CheckInstallation(t, promptManagerInstallation(), accountHuman(), "prompt-machine")
}
