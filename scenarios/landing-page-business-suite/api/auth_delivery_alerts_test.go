package main

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"landing-page-business-suite-api/internal/opsalert"
)

func TestDispatchEmailDeliveryAlertIsIdempotentAndSecretFree(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()
	alertType := "email_provider_quota_high"
	if _, err := server.db.Exec(`DELETE FROM auth_alert_log WHERE alert_type = $1`, alertType); err != nil {
		t.Fatalf("clean alert log: %v", err)
	}

	requests := make(chan []byte, 1)
	webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- body
		w.WriteHeader(http.StatusNoContent)
	}))
	defer webhook.Close()

	details := map[string]any{"provider": "mailgun", "used": 80, "ceiling": 100}
	for i := 0; i < 2; i++ {
		if err := server.dispatchEmailDeliveryAlert(context.Background(), opsalert.New(), webhook.URL, alertType, details); err != nil {
			t.Fatalf("dispatch %d: %v", i, err)
		}
	}

	var rows int
	if err := server.db.QueryRow(`SELECT COUNT(*) FROM auth_alert_log WHERE alert_type = $1`, alertType).Scan(&rows); err != nil {
		t.Fatalf("count alerts: %v", err)
	}
	if rows != 1 {
		t.Errorf("alert rows = %d, want 1 per window", rows)
	}
	var status string
	if err := server.db.QueryRow(`SELECT dispatch_status FROM auth_alert_log WHERE alert_type = $1`, alertType).Scan(&status); err != nil {
		t.Fatalf("read alert status: %v", err)
	}
	if status != "sent" {
		t.Errorf("dispatch_status = %q, want sent", status)
	}
	select {
	case body := <-requests:
		payload := string(body)
		if strings.Contains(payload, "password") || strings.Contains(payload, "api_key") || strings.Contains(payload, "token") {
			t.Errorf("alert payload appears to contain secret material: %s", payload)
		}
	default:
		t.Fatal("webhook did not receive the alert")
	}
}

func TestDispatchEmailDeliveryAlertRecoversInSameWindow(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()
	const kind = "email_no_eligible_route"
	var attempts atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hook.Close()
	send := func() error {
		return server.dispatchEmailDeliveryAlert(t.Context(), opsalert.New(), hook.URL, kind, map[string]any{"messages": 3})
	}
	if send() == nil {
		t.Fatal("expected first alert to fail")
	}
	for i := 0; i < 2; i++ {
		if err := send(); err != nil {
			t.Fatal(err)
		}
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("got %d requests, expected one failure then one successful retry", got)
	}
	var state string
	if err := server.db.QueryRow("SELECT dispatch_status FROM auth_alert_log WHERE alert_type=$1", kind).Scan(&state); err != nil || state != "sent" {
		t.Fatalf("state %q, error %v", state, err)
	}
}

func TestDispatchEmailDeliveryAlertFencesLostWorker(t *testing.T) {
	server, cleanup := setupTestServer(t)
	defer cleanup()
	const kind = "email_stale_fixture"
	var requests atomic.Int32
	var firstClaim time.Time
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hook.Close()
	send := func() error {
		return server.dispatchEmailDeliveryAlert(t.Context(), opsalert.New(), hook.URL, kind, map[string]any{"messages": 2})
	}
	window := time.Now().UTC().Truncate(providerAlertWindow)
	if err := server.db.QueryRow("INSERT INTO auth_alert_log(alert_type,window_start,claimed_at) VALUES ($1,$2,NOW()) RETURNING claimed_at", kind, window).Scan(&firstClaim); err != nil {
		t.Fatal(err)
	}
	if err := send(); err != nil || requests.Load() != 0 {
		t.Fatalf("live claim was not respected: %v", err)
	}
	if _, err := server.db.Exec("UPDATE auth_alert_log SET claimed_at=NOW()-INTERVAL '2 minutes' WHERE alert_type=$1", kind); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 4)
	for range 4 {
		go func() { results <- send() }()
	}
	for range 4 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var sent int
	if err := server.db.QueryRow("SELECT count(*) FROM auth_alert_log WHERE alert_type=$1 AND dispatch_status='sent' AND claimed_at<>$2", kind, firstClaim).Scan(&sent); err != nil || sent != 1 || requests.Load() != 1 {
		t.Fatalf("claims=%d sends=%d err=%v", sent, requests.Load(), err)
	}
}

func TestEmailDeliveryOutageReachesIndependentWebhook(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	s.routedDB = database.NewFromPrimary(s.db.(*sql.DB))
	s.mailDNSService = nil
	_, err := s.db.Exec(`INSERT INTO email_outbox(dedupe_key,purpose,recipient,sender,subject,text_body,expires_at,priority,status,last_error)
 VALUES ('alert-fixture','signin','private@example.test','sender@example.test','Sign in','private-body',NOW()-INTERVAL '1 minute',90,'retry','no eligible provider')`)
	if err != nil {
		t.Fatal(err)
	}
	var count atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "private") || strings.Contains(string(body), "@") {
			t.Error("alert exposed mail details")
		}
		if strings.Contains(string(body), "email_no_eligible_route") && count.Add(1) == 1 {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(204)
	}))
	defer hook.Close()
	if err := s.evaluateEmailDeliveryAlerts(t.Context(), hook.URL); err == nil {
		t.Fatal("operator alert failure disappeared")
	}
	if err := s.evaluateEmailDeliveryAlerts(t.Context(), hook.URL); err != nil {
		t.Fatal(err)
	}
	var sent int
	if err := s.db.QueryRow(`SELECT count(*) FROM auth_alert_log WHERE alert_type IN ('email_no_eligible_route','email_signin_older_than_token') AND dispatch_status='sent'`).Scan(&sent); err != nil || sent != 2 || count.Load() != 2 {
		t.Fatalf("sent=%d attempts=%d err=%v", sent, count.Load(), err)
	}
}
