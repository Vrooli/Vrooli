package googleauth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type exchangeTransport func(*http.Request) (*http.Response, error)

func (f exchangeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestExchangeUsesExactProfileVerifierAndSingleRequest(t *testing.T) {
	profile := Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "https://mail.example.test/callback"}
	verifier := strings.Repeat("v", 43)
	calls := 0
	e := CodeExchanger{Transport: exchangeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != googleTokenEndpoint || r.Method != "POST" {
			t.Fatalf("request %s %s", r.Method, r.URL)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		values, err := url.ParseQuery(string(body))
		if err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]string{"client_id": "client", "client_secret": "secret", "redirect_uri": profile.RedirectURI, "code": "code", "code_verifier": verifier, "grant_type": "authorization_code"} {
			if values.Get(key) != want {
				t.Errorf("%s mismatch", key)
			}
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"access_token":"access","refresh_token":"refresh","token_type":"Bearer","expires_in":3600,"id_token":"signed-id","scope":"openid https://www.googleapis.com/auth/gmail.readonly"}`))}, nil
	})}
	result, err := e.Exchange(context.Background(), profile, "secret", verifier, "code")
	if err != nil || result.AccessToken != "access" || result.RefreshToken != "refresh" || result.IDToken != "signed-id" || calls != 1 {
		t.Fatalf("unexpected result or request count: calls=%d err=%v", calls, err)
	}
}

func TestExchangeRejectsIncompleteAndNeverRetries(t *testing.T) {
	profile := Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://127.0.0.1:4444/callback"}
	verifier := strings.Repeat("v", 43)
	for name, body := range map[string]string{"no id": `{"access_token":"a","token_type":"Bearer","expires_in":3600,"scope":"openid https://www.googleapis.com/auth/gmail.readonly"}`, "wrong scope": `{"access_token":"a","token_type":"Bearer","expires_in":3600,"id_token":"id","scope":"openid"}`, "no expiry": `{"access_token":"a","token_type":"Bearer","id_token":"id","scope":"openid https://www.googleapis.com/auth/gmail.readonly"}`} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			e := CodeExchanger{Transport: exchangeTransport(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			if _, err := e.Exchange(context.Background(), profile, "", verifier, "code"); !errors.Is(err, ErrCodeExchange) || calls != 1 {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
		})
	}
	calls := 0
	e := CodeExchanger{Transport: exchangeTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": []string{"https://attacker.invalid"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if _, err := e.Exchange(context.Background(), profile, "", verifier, "code"); !errors.Is(err, ErrCodeExchange) || calls != 1 {
		t.Fatalf("redirect: %v calls=%d", err, calls)
	}
}
