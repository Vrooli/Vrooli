package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	webhooks "landing-page-business-suite-api/handlers/emailevents"
	"landing-page-business-suite-api/internal/accountsecurity"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/emaildelivery"
	"landing-page-business-suite-api/internal/emailevents"
)

// A real request and worker, isolated database, local HTTPS transport and
// fixture signing key. No public DNS, customer addresses or provider secrets.
func TestSignInSignedDeliveryJourney(t *testing.T) {
	t.Setenv("TEST_DATABASE_URL", "")
	db := setupTestDB(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := emaildelivery.SeedDefaults(ctx, db); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE email_providers SET enabled=(id='sendgrid')")
	const recipient = "buyer@example.invalid"
	auth := administration.NewUserAuthService(administration.UserAuthServiceOptions{Store: db, JWTIssuer: "fixture", OutboxEnabled: true, BaseURL: "https://fixture.invalid/auth/verify", SenderIdentity: "account@example.invalid"})
	started, err := auth.RequestSignIn(ctx, administration.SignInRequest{Email: recipient, BrowserBinding: testBinding})
	if err != nil {
		t.Fatal(err)
	}
	var sends atomic.Int32
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		var envelope struct {
			Args map[string]string `json:"custom_args"`
		}
		if json.NewDecoder(r.Body).Decode(&envelope) != nil || envelope.Args["lpbs_sign_in_request_id"] != started.RequestID {
			t.Error("missing request correlation")
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer provider.Close()
	svc := NewEmailServiceWithOptions(EmailServiceOptions{SendGridConfig: &SendGridConfig{APIKey: "fixture", FromEmail: "account@example.invalid"}, SendGridEndpoint: provider.URL, HTTPClient: provider.Client()})
	// Queue timestamps are UTC, even when the worker process runs elsewhere.
	local := time.FixedZone("worker", -5*3600)
	worker := emaildelivery.Worker{DB: db, Now: func() time.Time { return time.Now().In(local) }, Adapters: map[string]emaildelivery.Adapter{"sendgrid": emailDeliveryAdapter{service: svc}}}
	if processed, err := worker.ProcessOnce(ctx); err != nil || !processed {
		var state string
		var ready, alive bool
		queryErr := db.QueryRow("SELECT status,available_at<=NOW(),expires_at>NOW() FROM email_outbox WHERE recipient=$1", recipient).Scan(&state, &ready, &alive)
		t.Fatalf("dispatch %t %v state=%s ready=%t alive=%t query=%v", processed, err, state, ready, alive, queryErr)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	handler := webhooks.Handler(webhooks.Dependencies{Store: &emailevents.Repository{DB: db}, PublicKey: func() string { return base64.StdEncoding.EncodeToString(der) }, Now: func() time.Time { return now }})
	send := func(id, kind, email string, when time.Time, want int) {
		t.Helper()
		stamp := strconv.FormatInt(when.Unix(), 10)
		body, _ := json.Marshal([]map[string]any{{"event": kind, "email": email, "status": "550", "sg_event_id": id, "sg_message_id": "message.fixture", "timestamp": now.Unix(), "lpbs_sign_in_request_id": started.RequestID, "custom_args": map[string]string{"extra": "private"}}})
		hash := sha256.Sum256(append([]byte(stamp), body...))
		sig, err := ecdsa.SignASN1(rand.Reader, key, hash[:])
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/api/v1/webhooks/sendgrid", bytes.NewReader(body))
		req.Header.Set("X-Twilio-Email-Event-Webhook-Signature", base64.StdEncoding.EncodeToString(sig))
		req.Header.Set("X-Twilio-Email-Event-Webhook-Timestamp", stamp)
		rec := httptest.NewRecorder()
		handler(rec, req)
		if rec.Code != want {
			t.Fatalf("%s: HTTP %d want %d", id, rec.Code, want)
		}
	}
	security := accountsecurity.NewService(accountsecurity.Options{Store: db})
	check := func(outcome, delivery string, events, suppressed int) {
		t.Helper()
		expected := delivery
		if expected == "queued" {
			expected = "pending"
		}
		got, _, expiry, err := security.SignInDeliveryStatus(ctx, recipient, testBinding)
		if err != nil || got != expected || expiry.IsZero() {
			t.Errorf("initiating browser sees %q, expected %q with expiry: %v", got, expected, err)
		}
		other, reason, deadline, err := security.SignInDeliveryStatus(ctx, recipient, testBinding+"other")
		if err != nil || other != "pending" || reason != "" || !deadline.IsZero() {
			t.Fatal("another browser learned delivery state")
		}
		var ok bool
		err = db.QueryRow(`SELECT o.status=$1 AND a.outcome=$1 AND t.delivery_status=$2
 AND (SELECT COUNT(*) FROM auth_email_events)=$3
 AND (SELECT COUNT(*) FROM email_suppressions)=$4
 AND NOT EXISTS(SELECT 1 FROM auth_email_events WHERE raw_custom_args<>'{}'::jsonb)
 FROM auth_tokens t JOIN email_outbox o ON o.template_data->>'auth_token_id'=t.id::text
 JOIN email_attempts a ON a.outbox_id=o.id AND a.attempt_number=o.attempts WHERE t.id=$5`, outcome, delivery, events, suppressed, started.RequestID).Scan(&ok)
		if err != nil || !ok {
			t.Fatalf("expected %s/%s events=%d suppressed=%d: %v", outcome, delivery, events, suppressed, err)
		}
	}
	send("stale", "delivered", recipient, now.Add(-time.Hour), 401)
	check("unknown", "queued", 0, 0)
	send("mismatch", "delivered", "other@example.invalid", now, 200)
	check("unknown", "queued", 1, 0)
	send("delivery", "delivered", recipient, now, 200)
	send("delivery", "delivered", recipient, now, 200)
	check("accepted", "delivered", 2, 0)
	exec("ALTER TABLE email_suppressions ADD CONSTRAINT fixture_failure CHECK (false)")
	send("bounce", "bounce", recipient, now, 500)
	check("accepted", "delivered", 2, 0)
	exec("ALTER TABLE email_suppressions DROP CONSTRAINT fixture_failure")
	send("bounce", "bounce", recipient, now, 200)
	send("late-delivery", "delivered", recipient, now, 200)
	check("accepted", "rejected", 4, 1)
	if processed, err := worker.ProcessOnce(ctx); err != nil || processed || sends.Load() != 1 {
		t.Fatal("unexpected redispatch")
	}
}
