package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/servicetoken"
)

type bindingTransport func(*http.Request) (*http.Response, error)

func (f bindingTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestBindingClientChecksIdentityAndRevalidatesEveryRequest(t *testing.T) {
	id := "mb-" + strings.Repeat("x", 43)
	calls := 0
	status := 200
	client, err := NewBindingClient(func(context.Context) (string, error) { return "fixture-credential", nil }, BindingClientConfig{ResolveURL: func(context.Context) (string, error) { return "https://hub.example.test", nil }, HTTPClient: &http.Client{Transport: bindingTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://hub.example.test"+bindingResolverPath || r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Fatalf("request mismatch %s", r.URL)
		}
		var input map[string]string
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input["owner_subject"] != "owner" || input["connection_id"] != "connection" {
			t.Fatalf("input %v %v", input, err)
		}
		body := `{"owner_subject":"owner","connection_id":"connection","binding_id":"` + id + `","provider":"gmail","provider_account_id":"google-sub","address":"a@example.test","credential_version":"version","modify_enabled":true}`
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}, TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "fixture-token", ExpiresAt: time.Now().Add(time.Hour), Subject: bindingResolverSubject, Audience: bindingResolverAudience, Scopes: []string{bindingResolverScope}}, nil
	})}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Resolve(context.Background(), "owner", "connection", "")
	if err != nil || got.BindingID != id || !got.ModifyEnabled || got.SendEnabled {
		t.Fatalf("initial %+v %v", got, err)
	}
	if _, err = client.Resolve(context.Background(), "owner", "connection", "mb-"+strings.Repeat("y", 43)); !errors.Is(err, ErrBindingUnavailable) {
		t.Fatalf("changed binding: %v", err)
	}
	status = 404
	if _, err = client.Resolve(context.Background(), "owner", "connection", id); !errors.Is(err, ErrBindingUnavailable) || calls != 3 {
		t.Fatalf("revocation err=%v calls=%d", err, calls)
	}
}
func TestBindingClientRejectsMismatchedServiceIdentity(t *testing.T) {
	calls := 0
	client, err := NewBindingClient(func(context.Context) (string, error) { return "credential", nil }, BindingClientConfig{ResolveURL: func(context.Context) (string, error) { return "https://hub.example.test", nil }, HTTPClient: &http.Client{Transport: bindingTransport(func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("unexpected") })}, TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "token", ExpiresAt: time.Now().Add(time.Hour), Subject: "wrong", Audience: bindingResolverAudience, Scopes: []string{bindingResolverScope}}, nil
	})}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.Resolve(context.Background(), "owner", "connection", ""); !errors.Is(err, ErrBindingUnavailable) || calls != 0 {
		t.Fatalf("wrong identity: %v calls=%d", err, calls)
	}
}
