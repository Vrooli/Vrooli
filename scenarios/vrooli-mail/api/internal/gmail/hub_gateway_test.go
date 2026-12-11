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
)

type gatewayTransport func(*http.Request) (*http.Response, error)

func TestHubGatewayMapsAttachmentToTypedRead(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(accounts.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','google','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	calls := 0
	cfg := HubGatewayConfig{ResolveURL: func(context.Context) (string, error) { return "https://hub.example.test", nil }, HTTPClient: &http.Client{Transport: gatewayTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		var input hubReadRequest
		if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
			t.Fatal(err)
		}
		if input.Operation != "attachment" || input.MessageID != "message" || input.AttachmentID != "attachment" || input.Owner != "owner" || input.Binding != "binding" {
			t.Fatalf("input %+v", input)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"size":5,"data":"aGVsbG8"}`)), Header: make(http.Header)}, nil
	})}, TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "token", ExpiresAt: time.Now().Add(time.Hour), Subject: hubReadSubject, Audience: hubReadAudience, Scopes: []string{hubReadScope}}, nil
	})}}
	gateway, err := NewHubGateway(db, func(context.Context) (string, error) { return "credential", nil }, cfg)
	if err != nil {
		t.Fatal(err)
	}
	data, err := (Reader{Gateway: gateway}).GetAttachment(context.Background(), "binding", "message", "attachment")
	if err != nil || string(data) != "hello" || calls != 1 {
		t.Fatalf("attachment %q calls=%d err=%v", data, calls, err)
	}
}

func (f gatewayTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestHubGatewayUsesBoundIdentityAndServicePrincipal(t *testing.T) {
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
	status := 200
	cfg := HubGatewayConfig{ResolveURL: func(context.Context) (string, error) { return "https://hub.example.test", nil }, HTTPClient: &http.Client{Transport: gatewayTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://hub.example.test"+hubReadPath || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer service-token" {
			t.Fatalf("request %s", r.URL)
		}
		var body hubReadRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Owner != "owner" || body.Connection != "connection" || body.Binding != "binding" || body.Operation != "history" || body.HistoryID != "cursor" || body.MaxResults != 1 {
			t.Fatalf("input %+v", body)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"historyId":"next"}`)), Header: make(http.Header)}, nil
	})}, TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "service-token", ExpiresAt: time.Now().Add(time.Hour), Subject: hubReadSubject, Audience: hubReadAudience, Scopes: []string{hubReadScope}}, nil
	})}}
	gateway, err := NewHubGateway(db, func(context.Context) (string, error) { return "credential", nil }, cfg)
	if err != nil {
		t.Fatal(err)
	}
	reader := Reader{Gateway: gateway}
	page, err := reader.ListHistory(context.Background(), "binding", "cursor", "", 1)
	if err != nil || page.HistoryID != "next" || calls != 1 {
		t.Fatalf("history %+v %v calls=%d", page, err, calls)
	}
	if _, err = reader.ListHistory(database.WithTestMode(context.Background()), "binding", "cursor", "", 1); !errors.Is(err, ErrReadUnavailable) || calls != 1 {
		t.Fatalf("test mode reached live broker: %v calls=%d", err, calls)
	}
	status = 404
	if _, err = reader.ListHistory(context.Background(), "binding", "cursor", "", 1); !errors.Is(err, ErrHistoryExpired) {
		t.Fatalf("expired: %v", err)
	}
	if _, err = reader.ListHistory(context.Background(), "wrong", "cursor", "", 1); !errors.Is(err, ErrReadUnavailable) || calls != 2 {
		t.Fatalf("wrong binding %v calls=%d", err, calls)
	}
}
func TestHubGatewayRejectsWrongServiceIdentity(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(accounts.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','google','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	calls := 0
	cfg := HubGatewayConfig{ResolveURL: func(context.Context) (string, error) { return "https://hub.example.test", nil }, HTTPClient: &http.Client{Transport: gatewayTransport(func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("unexpected") })}, TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "token", ExpiresAt: time.Now().Add(time.Hour), Subject: "other", Audience: hubReadAudience, Scopes: []string{hubReadScope}}, nil
	})}}
	gateway, err := NewHubGateway(db, func(context.Context) (string, error) { return "credential", nil }, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = (Reader{Gateway: gateway}).GetProfile(context.Background(), "binding"); !errors.Is(err, ErrReadUnavailable) || calls != 0 {
		t.Fatalf("wrong identity %v calls=%d", err, calls)
	}
}

func TestHubGatewayMapsSentRecoveryToTypedOperations(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(accounts.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','google','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	var inputs []hubReadRequest
	cfg := HubGatewayConfig{ResolveURL: func(context.Context) (string, error) { return "https://hub.example.test", nil }, HTTPClient: &http.Client{Transport: gatewayTransport(func(r *http.Request) (*http.Response, error) {
		var in hubReadRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, in)
		body := `{"messages":[]}`
		if in.Operation == "message_raw" {
			body = `{"id":"msg","threadId":"thread","labelIds":["SENT"],"raw":"eA"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}, TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "service-token", ExpiresAt: time.Now().Add(time.Hour), Subject: hubReadSubject, Audience: hubReadAudience, Scopes: []string{hubReadScope}}, nil
	})}}
	gateway, err := NewHubGateway(db, func(context.Context) (string, error) { return "credential", nil }, cfg)
	if err != nil {
		t.Fatal(err)
	}
	reader := Reader{Gateway: gateway}
	if _, err = reader.FindSentCandidates(context.Background(), "binding", "<id@example.test>", "next", 10); err != nil {
		t.Fatal(err)
	}
	if _, err = reader.GetRawSentMessage(context.Background(), "binding", "msg"); err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 2 || inputs[0].Operation != "sent_lookup" || inputs[0].RFCMessageID != "<id@example.test>" || inputs[0].PageToken != "next" || inputs[0].Owner != "owner" || inputs[1].Operation != "message_raw" || inputs[1].MessageID != "msg" {
		t.Fatalf("inputs %+v", inputs)
	}
}
