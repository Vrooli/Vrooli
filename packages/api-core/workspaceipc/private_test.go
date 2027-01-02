package workspaceipc

import (
	"context"
	"encoding/json"
	"github.com/vrooli/api-core/workspaceipc/desktop"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestPrivateDesktopRequestBypassesExternalExchangeOnlyInsideBundle(t *testing.T) {
	const caller, provider = "web-console", "agent-manager"
	link := desktop.Link{Provider: provider, Caller: caller, Channel: desktop.Browser}
	server, client, err := link.Pair()
	if err != nil {
		t.Fatal(err)
	}
	old := desktopLinks
	defer func() { desktopLinks = old }()
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("VROOLI_SCENARIO", provider)
	desktopLinks = map[string]string{link.Key(): server}
	stop, err := ServePrivate(t.Context(), provider, caller, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.URL.Path != "/view" {
			t.Error("unexpected credential or route")
		}
		w.WriteHeader(204)
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	t.Setenv("VROOLI_SCENARIO", caller)
	raw, _ := json.Marshal(map[string]string{link.Key(): client})
	t.Setenv(LaunchEnv, string(raw))
	desktopLinks = readLaunchLinks()
	if _, ok := os.LookupEnv(LaunchEnv); ok {
		t.Fatal("child could inherit private links")
	}
	external := func(context.Context) (string, error) {
		t.Fatal("unexpected external discovery or exchange")
		return "", nil
	}
	post := func() (*http.Response, error) {
		return PostJSON(t.Context(), PrivateClient(provider, caller, 2*time.Second), nil, external, external, "/view", nil)
	}
	res, err := post()
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatal(res.StatusCode)
	}
	desktopLinks = nil
	if _, err := post(); err == nil {
		t.Fatal("missing link accepted")
	}
	t.Setenv("VROOLI_AUTH_MODE", "remote_vrooli")
	if PrivateClient(provider, caller, time.Second) != nil {
		t.Fatal("remote mode selected private channel")
	}
}
func TestPublicDeploymentRequiresServiceToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer verified" {
			t.Error("missing service credential")
		}
	}))
	defer server.Close()
	resolve := func(context.Context) (string, error) { return server.URL, nil }
	for _, credential := range []string{"", "verified"} {
		token := func(context.Context) (string, error) { return credential, nil }
		res, err := PostJSON(t.Context(), nil, server.Client(), resolve, token, "/view", nil)
		if credential == "" {
			if err != ErrServiceIdentity {
				t.Fatal("missing token accepted")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
}

func TestDesktopLinksSeparateBrowserAndWorkspaceForSamePair(t *testing.T) {
	const caller, provider = "device-control", "agent-manager"
	old := desktopLinks
	defer func() { desktopLinks = old }()
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("VROOLI_SCENARIO", provider)
	desktopLinks = map[string]string{}
	clients := map[string]string{}
	for _, channel := range []string{desktop.Browser, desktop.Workspace} {
		link := desktop.Link{Provider: provider, Caller: caller, Channel: channel}
		server, client, err := link.Pair()
		if err != nil {
			t.Fatal(err)
		}
		desktopLinks[link.Key()] = server
		clients[link.Key()] = client
		serve := ServePrivate
		if channel == desktop.Workspace {
			serve = Serve
		}
		stop, err := serve(t.Context(), provider, caller, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Test-Channel", channel)
			w.WriteHeader(http.StatusNoContent)
		}))
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
	}
	desktopLinks = clients
	t.Setenv("VROOLI_SCENARIO", caller)
	for channel, client := range map[string]*http.Client{desktop.Workspace: NewClient(provider, time.Second), desktop.Browser: PrivateClient(provider, caller, time.Second)} {
		res, err := client.Get(BaseURL + "/check")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		client.CloseIdleConnections()
		if res.Header.Get("X-Test-Channel") != channel {
			t.Fatalf("%s reached %s", channel, res.Header.Get("X-Test-Channel"))
		}
	}
}
