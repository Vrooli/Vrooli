package expiry

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"compute-manager/internal/integration"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
	"compute-manager/internal/provision"
	"compute-manager/internal/store"
)

func TestRentalSettlementResumesAfterSignInAndRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "rental.db")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { db.Close() })
		return db
	}
	db := open()
	_, err := db.Exec(store.Schema() + `
 INSERT INTO instances(id,provider,provider_instance_id,tenant,state,expires_at,reservation_id,created_at)
 VALUES('vm','fake','vm','buyer','running','2026-09-03T01:00:00Z','hold','2026-09-03T00:00:00Z');
 INSERT INTO instance_intents(id,idempotency_key,requested_by,provider,state,instance_id,created_at)
 VALUES('intent','order','buyer','fake','fulfilled','vm','2026-09-03T00:00:00Z');
 INSERT INTO reservations(id,intent_id,instance_id,meter_key,state,held_at,quantity)
 VALUES('hold','intent','vm','compute_minutes','held','2026-09-03T00:00:00Z',60);`)
	if err != nil {
		t.Fatal(err)
	}
	settled := make(chan int64, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/usage/reservations/hold/finalize" || r.Header.Get("Authorization") != "Bearer restored" {
			t.Error("wrong settlement request")
		}
		var amount struct {
			Actual int64 `json:"actual_amount"`
		}
		if err := json.NewDecoder(r.Body).Decode(&amount); err != nil {
			t.Error(err)
		}
		settled <- amount.Actual
		_, _ = w.Write([]byte(`{"reservation_id":"hold","status":"finalized","actual_amount":60}`))
	}))
	defer server.Close()
	now := time.Date(2026, 9, 3, 1, 0, 0, 0, time.UTC)
	p := &provider.Fake{Instances: map[string]provider.Instance{"vm": {ID: "vm"}}}
	online := false
	sweep := func() error {
		clock := func() time.Time { return now }
		credits := &integration.LPBSCredits{BaseURL: server.URL, Token: func(context.Context) (string, error) {
			if !online {
				return "", errors.New("signed out")
			}
			return "restored", nil
		}}
		owner := provision.Service{DB: db, Now: clock, Meter: meter.Service{Credits: credits}}
		return (Sweeper{DB: db, Provider: p, Now: clock, Finalize: owner.FinalizeReservation}).Run(ctx)
	}
	check := func(want string) {
		t.Helper()
		var got string
		if err := db.QueryRow("SELECT i.state||'/'||op.state||'/'||r.state FROM instances i JOIN release_operations op ON op.instance_id=i.id JOIN reservations r ON r.id=i.reservation_id").Scan(&got); err != nil || got != want {
			t.Fatalf("state %q want %q err %v", got, want, err)
		}
	}
	if sweep() == nil {
		t.Fatal("missing settlement failure")
	}
	check("destroyed/failed/held")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	now = now.Add(2 * time.Hour)
	online = true
	if _, err = db.Exec("UPDATE instance_intents SET requested_by='other'"); err != nil {
		t.Fatal(err)
	}
	if err := sweep(); err != nil {
		t.Fatal(err)
	}
	check("destroyed/failed/held")
	if len(settled) != 0 {
		t.Fatal("settled for the wrong owner")
	}
	if _, err = db.Exec("UPDATE instance_intents SET requested_by='buyer'"); err != nil {
		t.Fatal(err)
	}
	if err := sweep(); err != nil {
		t.Fatal(err)
	}
	check("destroyed/released/finalized")
	// Simulate a crash after the ledger was updated, before the receipt closed.
	if _, err = db.Exec("UPDATE release_operations SET state='pending'"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	if err := sweep(); err != nil {
		t.Fatal(err)
	}
	check("destroyed/released/finalized")
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM usage_records WHERE tenant='buyer' AND instance_id='vm' AND quantity=60 AND started_at='2026-09-03T00:00:00Z' AND ended_at='2026-09-03T01:00:00Z'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected one original usage interval after recovery, got %d: %v", count, err)
	}
	if p.DestroyCalls != 1 || len(settled) != 1 || <-settled != 60 {
		t.Fatal("repeated deletion, duplicate settlement or downtime counted")
	}
}
