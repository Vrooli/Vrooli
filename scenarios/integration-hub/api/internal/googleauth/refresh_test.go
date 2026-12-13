package googleauth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type refreshTransport func(*http.Request) (*http.Response, error)

func (f refreshTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRefreshUsesFixedEndpointAndKeepsCredentialsOutOfErrors(t *testing.T) {
	profile := Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "owner/ref", ClientSecretVersion: "version", RedirectURI: "https://example.test/callback"}
	now := time.Unix(100, 0)
	r := Refresher{Now: func() time.Time { return now }, Transport: refreshTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != googleTokenEndpoint || req.Method != "POST" {
			t.Fatalf("endpoint: %s %s", req.Method, req.URL)
		}
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if req.Form.Get("grant_type") != "refresh_token" || req.Form.Get("refresh_token") != "synthetic-refresh" || req.Form.Get("client_secret") != "synthetic-secret" {
			t.Fatal("invalid request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"access_token":"synthetic-access","token_type":"Bearer","expires_in":3600,"scope":"https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/drive"}`))}, nil
	})}
	token, err := r.Refresh(context.Background(), profile, "synthetic-secret", "synthetic-refresh")
	if err != nil || token.AccessToken != "synthetic-access" || !token.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("refresh result: %+v %v", token, err)
	}
	r.Transport = refreshTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("synthetic-secret") })
	if _, err = r.Refresh(context.Background(), profile, "synthetic-secret", "synthetic-refresh"); !errors.Is(err, ErrRefreshUnavailable) || strings.Contains(err.Error(), "synthetic-secret") {
		t.Fatalf("unsafe error: %v", err)
	}
}

func TestRefreshRejectsRedirectAndInvalidTokens(t *testing.T) {
	profile := Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://127.0.0.1:5555/callback"}
	for name, result := range map[string]string{"blank": `{"access_token":"","token_type":"Bearer","expires_in":1}`, "wrong type": `{"access_token":"token","token_type":"other","expires_in":1}`, "no expiry": `{"access_token":"token","token_type":"Bearer"}`} {
		t.Run(name, func(t *testing.T) {
			r := Refresher{Now: time.Now, Transport: refreshTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(result))}, nil
			})}
			if _, err := r.Refresh(context.Background(), profile, "", "refresh"); !errors.Is(err, ErrRefreshUnavailable) {
				t.Fatal(err)
			}
		})
	}
	r := Refresher{Now: time.Now, Transport: refreshTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 302, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if _, err := r.Refresh(context.Background(), profile, "", "refresh"); !errors.Is(err, ErrRefreshUnavailable) {
		t.Fatal(err)
	}
}
