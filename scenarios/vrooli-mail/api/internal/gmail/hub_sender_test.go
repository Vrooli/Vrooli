package gmail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/servicetoken"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
)

func TestHubSenderUsesExactBindingAndDoesNotRetry(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(accounts.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','google','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	calls := 0
	fail := false
	cfg := HubGatewayConfig{ResolveURL: func(context.Context) (string, error) { return "https://hub.example.test", nil }, HTTPClient: &http.Client{Transport: gatewayTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://hub.example.test"+hubSendPath || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer sender-token" {
			t.Fatalf("request %s %s", r.Method, r.URL)
		}
		var input struct {
			Owner      string `json:"owner_subject"`
			Connection string `json:"connection_id"`
			Binding    string `json:"binding_id"`
			Thread     string `json:"thread_id"`
			Raw        []byte `json:"raw"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Owner != "owner" || input.Connection != "connection" || input.Binding != "binding" || input.Thread != "thread" || string(input.Raw) != "synthetic" {
			t.Fatalf("input %+v %v", input, err)
		}
		if fail {
			return nil, errors.New("lost response")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"message_id":"message","thread_id":"thread"}`)), Header: make(http.Header)}, nil
	})}, TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "sender-token", ExpiresAt: time.Now().Add(time.Hour), Subject: hubSendSubject, Audience: hubReadAudience, Scopes: []string{hubSendScope}}, nil
	})}}
	sender, err := NewHubSender(db, func(context.Context) (string, error) { return "credential", nil }, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = sender.Submit(database.WithTestMode(context.Background()), "binding", "thread", []byte("synthetic")); err == nil || calls != 0 {
		t.Fatal("test mode reached live broker")
	}
	if _, err = sender.Submit(context.Background(), "wrong", "thread", []byte("synthetic")); err == nil || calls != 0 {
		t.Fatal("wrong binding reached broker")
	}
	got, err := sender.Submit(context.Background(), "binding", "thread", []byte("synthetic"))
	if err != nil || got.MessageID != "message" || calls != 1 {
		t.Fatalf("receipt %+v %v calls=%d", got, err, calls)
	}
	fail = true
	if _, err = sender.Submit(context.Background(), "binding", "thread", []byte("synthetic")); err == nil || calls != 2 {
		t.Fatalf("lost response %v calls=%d", err, calls)
	}
	noToken, err := NewHubSender(db, func(context.Context) (string, error) { return "credential", nil }, HubGatewayConfig{
		ResolveURL: cfg.ResolveURL,
		TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
			return servicetoken.Exchanged{}, errors.New("synthetic token exchange unavailable")
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = noToken.Submit(context.Background(), "binding", "thread", []byte("synthetic")); !errors.Is(err, communication.ErrProviderNotDispatched) || calls != 2 {
		t.Fatalf("pre-dispatch token failure = %v calls=%d", err, calls)
	}
}
