package googleauth

import (
	"net/url"
	"strings"
	"testing"
)

func TestAuthorizationURLUsesPKCEAndReadOnlyGmailScope(t *testing.T) {
	p := Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "secret-ref", ClientSecretVersion: "v1", RedirectURI: "https://example.test/callback"}
	state := strings.Repeat("s", 32)
	nonce := strings.Repeat("n", 32)
	// RFC 7636 appendix B example.
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	raw, err := AuthorizationURL(p, state, nonce, verifier)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	checks := map[string]string{"response_type": "code", "client_id": "client", "redirect_uri": p.RedirectURI, "state": state, "nonce": nonce, "code_challenge_method": "S256", "code_challenge": "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM", "access_type": "offline"}
	for k, want := range checks {
		if got := q.Get(k); got != want {
			t.Errorf("%s = %q; want %q", k, got, want)
		}
	}
	if u.Scheme != "https" || u.Host != "accounts.google.com" {
		t.Fatalf("unexpected authorization endpoint: %s", u.Host)
	}
	if q.Get("scope") != "openid email "+gmailReadScope {
		t.Fatalf("unexpected scopes: %q", q.Get("scope"))
	}
	if q.Get("prompt") != "" {
		t.Fatal("ordinary authorization forced consent")
	}
	for _, withSend := range []bool{false, true} {
		reauth, err := authorizationURL(p, state, nonce, verifier, consentIntent{send: withSend, reauthorize: true})
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(reauth)
		if err != nil || u.Query().Get("prompt") != "consent" || strings.Contains(u.Query().Get("scope"), gmailSendScope) != withSend {
			t.Fatalf("reauthorization changed scopes: %s %v", reauth, err)
		}
	}
	if strings.Contains(raw, verifier) || strings.Contains(raw, p.ClientSecretRef) {
		t.Fatal("authorization URL exposed private material")
	}
	if _, err := AuthorizationURL(p, "short", nonce, verifier); err == nil {
		t.Fatal("short state accepted")
	}
	if _, err := AuthorizationURL(p, state, nonce, verifier+" "); err == nil {
		t.Fatal("invalid verifier accepted")
	}
}
