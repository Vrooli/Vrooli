package authn

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
)

func TestDesktopClientPinsSessionToOneOrigin(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected forwarding") }))
	defer target.Close()
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vrooli-Local-Session") != "fixture" {
			t.Error("missing proof")
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer service.Close()
	for _, base := range []string{"http://example.org", "https://127.0.0.1@other", "http://127.0.0.1?query=1", "file://127.0.0.1/", "http://[::2]"} {
		if _, err := NewDesktopClient(nil, base, "fixture"); err == nil {
			t.Errorf("accepted %q", base)
		}
	}
	c, err := NewDesktopClient(nil, strings.Replace(service.URL, "127.0.0.1", "localhost", 1), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", c.BaseURL()+"/test", nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 307 || req.Header.Get("X-Vrooli-Local-Session") != "" {
		t.Fatal("redirect followed or caller request mutated")
	}
	req, _ = http.NewRequest("GET", target.URL, nil)
	if _, err := c.Do(req); err == nil {
		t.Fatal("destination change accepted")
	}
}

func TestLocalClientForMultiProviderForwardsExactSingleProof(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	keys := httptest.NewServer(jwksHandler(key))
	defer keys.Close()
	const target = "compute-manager"
	const procedure = "/vrooli.compute_manager.v1.instance.InstanceService/GetInstance"
	seen := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("Authorization") + "|" + r.Header.Get("X-Vrooli-Local-Session")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	missing := missingTestProvider{}
	cfgJWT := Config{Providers: []Provider{
		NewScenarioAuthenticatorProvider(JWTConfig{Audience: "scenario-authenticator:" + target, JWKSURL: keys.URL}),
		missing,
	}}
	cfgLocal := Config{Providers: []Provider{
		NewPersonalLocalProviderWithSessionToken("fixture"),
		missing,
	}}
	resolve := func(context.Context, string) (string, error) { return server.URL, nil }
	next := time.Now().Add(time.Minute)
	makeReq := func(authorization string, local string) *http.Request {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "127.0.0.1:4343"
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		if local != "" {
			req.Header.Set("X-Vrooli-Local-Session", local)
		}
		return req
	}
	token := signJWT(t, key, map[string]any{"iss": "scenario-authenticator", "user_id": "alice", "scope": []string{"compute-manager:write"}, "aud": []string{"scenario-authenticator:" + target}, "exp": next.Unix()})
	client, err := cfgJWT.LocalClientFor(makeReq("Bearer "+token, ""), target, procedure, "compute-manager:write", resolve)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := http.NewRequest("POST", server.URL+procedure, nil)
	res, err := client.Do(out)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if seen != "Bearer "+token+"|" {
		t.Fatalf("forwarded proof = %q", seen)
	}
	client, err = cfgLocal.LocalClientFor(makeReq("", "fixture"), target, procedure, "compute-manager:write", resolve)
	if err != nil {
		t.Fatal(err)
	}
	out, _ = http.NewRequest("POST", server.URL+procedure, nil)
	res, err = client.Do(out)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if seen != "|fixture" {
		t.Fatalf("forwarded desktop proof = %q", seen)
	}
	if _, err := cfgJWT.LocalClientFor(makeReq("Bearer "+token, "fixture"), target, procedure, "compute-manager:write", resolve); err == nil {
		t.Fatal("multiple proof channels were accepted")
	}
	readOnly := signJWT(t, key, map[string]any{"iss": "scenario-authenticator", "user_id": "alice", "scope": []string{"compute-manager:read"}, "aud": []string{"scenario-authenticator:" + target}, "exp": next.Unix()})
	if _, err := cfgJWT.LocalClientFor(makeReq("Bearer "+readOnly, ""), target, procedure, "compute-manager:write", resolve); err == nil {
		t.Fatal("missing write capability was accepted")
	}
}

func TestLocalReadClientUsesOnlyCurrentNativeSession(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	keys := httptest.NewServer(jwksHandler(key))
	defer keys.Close()
	const shared = "scenario-authenticator:default"
	const product = "scenario-authenticator:system-monitor"
	const compute = "scenario-authenticator:compute-manager"
	const read = "compute-manager:read"
	const procedure = "/instance.InstanceService/ListFleetRentals"
	verifier := func(aud string) Config {
		return Config{Providers: []Provider{NewScenarioAuthenticatorProvider(JWTConfig{Audience: aud, CookieName: "owner", JWKSURL: keys.URL})}}
	}
	recipient := verifier(shared)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Vrooli-Local-Session") != "" || r.URL.Path != procedure {
			t.Error("wrong credential or target")
		}
		p, err := recipient.Authenticate(r.Context(), r)
		if err != nil || !p.IsHuman() {
			http.Error(w, "unverified", 403)
			return
		}
		w.Header().Set("Test-Subject", p.Subject)
	}))
	defer server.Close()
	resolutions := 0
	resolve := func(_ context.Context, target string) (string, error) {
		if target != "compute-manager" {
			t.Fatal("wrong service")
		}
		resolutions++
		return server.URL, nil
	}
	issue := func(owner, scope string, aud []string, expiry time.Time) string {
		return signJWT(t, key, map[string]any{"iss": "scenario-authenticator", "user_id": owner, "scope": []string{scope}, "aud": aud, "exp": expiry.Unix()})
	}
	next := time.Now().Add(time.Minute)
	cfg := verifier(shared)
	for _, owner := range []string{"alice", "alice", "bob"} {
		req := httptest.NewRequest("GET", "/machines?view=fleet", nil)
		token := issue(owner, read, []string{shared}, next.Add(time.Duration(resolutions)*time.Second))
		if resolutions == 1 {
			req.Header.Set("Authorization", "Bearer "+token)
		} else {
			req.AddCookie(&http.Cookie{Name: "owner", Value: token})
		}
		req.AddCookie(&http.Cookie{Name: "private", Value: "unrelated"})
		client, err := cfg.LocalReadClient(req, "compute-manager", procedure, resolve)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/instance.InstanceService/DestroyInstance", procedure + "?other=1"} {
			bad, _ := http.NewRequest("POST", server.URL+path, nil)
			if _, err := client.Do(bad); err == nil {
				t.Fatal("different request accepted")
			}
		}
		out, _ := http.NewRequest("POST", server.URL+procedure, nil)
		res, err := client.Do(out)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.Header.Get("Test-Subject") != owner || out.Header.Get("Authorization") != "" {
			t.Fatal("session continuity failed")
		}
	}
	native := issue("alice", read, []string{shared}, next)
	for _, tc := range []struct {
		name, token string
		config      Config
		extra       string
	}{
		{"signed out", "", cfg, ""},
		{"expired", issue("alice", read, []string{shared}, time.Now().Add(-time.Hour)), cfg, ""},
		{"other grant", issue("alice", "system-monitor:read", []string{shared}, next), cfg, ""},
		{"product only", issue("alice", read, []string{product}, next), verifier(product), ""},
		{"recipient only", issue("alice", read, []string{compute}, next), cfg, ""},
		{"agent", native, cfg, "X-Agent-Identity-Token"},
		{"mixed", native, cfg, "X-Vrooli-Local-Session"},
		{"cookie and bearer", native, cfg, "Cookie"},
		{"unverified", native + "invalid", cfg, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			if tc.extra != "" {
				req.Header.Set(tc.extra, "owner=other")
			}
			if _, err := tc.config.LocalReadClient(req, "compute-manager", procedure, resolve); err == nil {
				t.Fatal("accepted invalid session")
			}
		})
	}
	if resolutions != 3 {
		t.Fatalf("unexpected lookups: %d", resolutions)
	}
}

type missingTestProvider struct{}

func (missingTestProvider) Source() identity.AuthSource { return identity.SourceCloudflareAccess }
func (missingTestProvider) VerifyRequest(context.Context, *http.Request) (identity.Principal, error) {
	return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceCloudflareAccess)
}
