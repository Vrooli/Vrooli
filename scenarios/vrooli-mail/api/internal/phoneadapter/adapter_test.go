package phoneadapter

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	internalphone "vrooli-mail/internal/phone"
)

func testAdapter(t *testing.T, sender Sender) (Adapter, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(internalphone.Schema()); err != nil {
		t.Fatalf("schema: %v", err)
	}
	repo := internalphone.NewSQLRepository(db)
	ctx := context.Background()
	if err := repo.Create(ctx, internalphone.Account{ID: "p1", Provider: "phone", ProviderAccountID: "+15550000000", BindingID: "b1", Address: "+15550000000", Platform: internalphone.PlatformIOS}); err != nil {
		t.Fatalf("create account: %v", err)
	}
	store := internalphone.MessageStore{DB: db, Now: time.Now}
	if err := store.Ingest(ctx, internalphone.Message{AccountID: "p1", MessageID: "g1", Sender: "22395", Body: "Your verification code is 482913", ReceivedUnixMS: time.Now().UnixMilli()}); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	codes := internalphone.PhoneCodeService{
		Messages: store,
		Accounts: repo,
		Allow:    internalphone.PhoneCodePolicyFunc(func(context.Context) (bool, error) { return true, nil }),
		Now:      time.Now,
	}
	return Adapter{Resolver: SQLResolver{Repo: repo}, Codes: codes, Sender: sender, Now: time.Now}, db
}

func post(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthEndpoint(t *testing.T) {
	adapter, _ := testAdapter(t, nil)
	h := adapter.Handler()

	ok := post(t, h, "/v1/health", `{"persona_id":"pe","channel_id":"c","address":"+15550000000","credential_ref":"ref"}`)
	if ok.Code != http.StatusOK {
		t.Fatalf("known address should be healthy: %d (%s)", ok.Code, ok.Body.String())
	}
	missing := post(t, h, "/v1/health", `{"address":"+19999999999"}`)
	if missing.Code != http.StatusServiceUnavailable {
		t.Fatalf("unknown address should be unavailable: %d", missing.Code)
	}
}

func TestCodeEndpointReturnsBoundedCode(t *testing.T) {
	adapter, _ := testAdapter(t, nil)
	h := adapter.Handler()

	rec := post(t, h, "/v1/code", `{"persona_id":"pe","channel_id":"c","address":"+15550000000","credential_ref":"ref","purpose":"verification"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("code retrieval failed: %d (%s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Code      string `json:"code"`
		ExpiresAt string `json:"expires_at"`
		Adapter   string `json:"adapter"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Code != "482913" {
		t.Fatalf("wrong code: %q", body.Code)
	}
	if body.Adapter != AdapterName {
		t.Fatalf("wrong adapter name: %q", body.Adapter)
	}
	expires, err := time.Parse(time.RFC3339, body.ExpiresAt)
	if err != nil || expires.IsZero() {
		t.Fatalf("expires_at must be a non-zero RFC3339 time: %q (%v)", body.ExpiresAt, err)
	}
	// Persona's seam rejects an incomplete code, so both fields must be present.
	if body.Code == "" || body.ExpiresAt == "" {
		t.Fatal("adapter returned an incomplete one-time code")
	}

	unknown := post(t, h, "/v1/code", `{"address":"+19999999999","purpose":"verification"}`)
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown account should 404: %d", unknown.Code)
	}
}

func TestSendFailsClosedWithoutTransport(t *testing.T) {
	adapter, _ := testAdapter(t, nil)
	rec := post(t, adapter.Handler(), "/v1/send", `{"from_address":"+15550000000","recipient":"+15551112222","body":"hi"}`)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("unconfigured send must fail closed: %d", rec.Code)
	}
}

func TestSendUsesConfiguredTransport(t *testing.T) {
	adapter, _ := testAdapter(t, fakeSender{})
	rec := post(t, adapter.Handler(), "/v1/send", `{"from_address":"+15550000000","recipient":"+15551112222","body":"hi"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("configured send failed: %d (%s)", rec.Code, rec.Body.String())
	}
	var body struct {
		MessageID string `json:"message_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.MessageID == "" {
		t.Fatal("send must return a message_id")
	}
}

func TestTokenEnforcedWhenConfigured(t *testing.T) {
	adapter, _ := testAdapter(t, nil)
	adapter.Token = "secret"
	h := adapter.Handler()

	unauth := post(t, h, "/v1/health", `{"address":"+15550000000"}`)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("missing token should be rejected: %d", unauth.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/health", strings.NewReader(`{"address":"+15550000000"}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid token should pass: %d", rec.Code)
	}
}

type fakeSender struct{}

func (fakeSender) Send(context.Context, string, string, string) (string, error) {
	return "out-1", nil
}
