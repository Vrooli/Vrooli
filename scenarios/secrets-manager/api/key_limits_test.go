package main

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
)

// [REQ:SEC-KEY-001]
func TestDailyKeyCapStopsConcurrentBrokerCalls(t *testing.T) {
	for _, backend := range []string{"memory", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			manager := newPasswordManager(nil)
			if backend == "sqlite" {
				manager = sqliteJobManager(t)
			}
			exerciseKeyCap(t, manager)
		})
	}
}

func TestPostgresDailyKeyCap(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	ctx := t.Context()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverPostgres, DSN: isolatedPostgresDSN(t), MaxOpenConns: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initializeVaultStorage(ctx, db.Primary(), database.DriverPostgres); err != nil {
		t.Fatal(err)
	}
	p := newPasswordManager(db)
	if err := p.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	exerciseKeyCap(t, p)
	items, err := p.listItems(ctx, "local", "personal", "", false, 1, 100)
	if err != nil || len(items) != 1 || items[0].UseCount != 2 {
		t.Fatalf("usage projection %v %v", items, err)
	}
}

func exerciseKeyCap(t *testing.T, manager *PasswordManager) {
	t.Helper()
	ctx := t.Context()
	var calls atomic.Int64
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(204) }))
	defer site.Close()
	item, err := manager.createItem(ctx, "local", "personal", "owner", "synthetic-key", createItemInput{Type: "api_credential", Name: "Invented", URI: site.URL, Who: itemWhoSomeAgents, Fields: map[string]string{"token": "invented-key"}})
	if err != nil {
		t.Fatal(err)
	}
	grant, err := manager.createGrant(ctx, "local", "owner", createGrantInput{VaultID: "personal", ItemID: item.ID, PrincipalType: "agent", PrincipalID: "worker", Operations: []string{"use"}, Target: site.URL, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	session, token, err := manager.createBrokerSession(ctx, "local", "worker", brokerSessionInput{GrantID: grant.ID, ItemID: item.ID, TargetOrigin: site.URL, AllowInternal: true})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	limit := keyLimit{Limit: 1000000, Cost: 400000}
	if _, err := manager.keyBudget(ctx, "local", item.ID, &limit, now); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	var denied atomic.Int64
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			_, err := manager.brokerOperation(ctx, "local", "worker", session.ID, token, brokerOperationInput{Method: "GET", Path: "/"})
			if errors.Is(err, errDailyLimit) {
				denied.Add(1)
			} else if err != nil {
				t.Error(err)
			}
		}()
	}
	group.Wait()
	if calls.Load() != 2 || denied.Load() != 6 {
		t.Fatalf("service saw %d requests, denied %d", calls.Load(), denied.Load())
	}
	if manager.db != nil {
		manager = newPasswordManager(manager.db)
	}
	current, err := manager.keyBudget(ctx, "local", item.ID, &limit, now)
	if err != nil || current.Reserved != 800000 {
		t.Fatalf("reconfiguration lost reservations: %#v %v", current, err)
	}
	if err = manager.reserveKeyUse(ctx, "local", item.ID, now); !errors.Is(err, errDailyLimit) {
		t.Fatalf("expected same-day limit: %v", err)
	}
	if err = manager.reserveKeyUse(ctx, "local", item.ID, now.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	current, err = manager.keyBudget(ctx, "local", item.ID, nil, now.Add(24*time.Hour))
	if err != nil || current.Reserved != 400000 {
		t.Fatal("did not reset on new UTC day")
	}
}

func TestRecoveredKeyDoesNotSpendTheSameBudgetAgain(t *testing.T) {
	for _, manager := range []*PasswordManager{newPasswordManager(nil), sqliteJobManager(t)} {
		ctx := t.Context()
		item, err := manager.createItem(ctx, "local", "personal", "owner", "budget-recovery", createItemInput{Type: "api_credential", Name: "Synthetic", Fields: map[string]string{"token": "sample"}})
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		if _, err = manager.keyBudget(ctx, "local", item.ID, &keyLimit{Limit: 5, Cost: 1}, now); err != nil {
			t.Fatal(err)
		}
		if _, err = manager.activateRecovery(ctx, "local", "owner", 1); err != nil {
			t.Fatal(err)
		}
		if err = manager.reserveKeyUse(ctx, "local", item.ID, now); !errors.Is(err, errDailyLimit) {
			t.Fatalf("restored balance allowed use: %v", err)
		}
		if err = manager.reserveKeyUse(ctx, "local", item.ID, now.Add(24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
}
