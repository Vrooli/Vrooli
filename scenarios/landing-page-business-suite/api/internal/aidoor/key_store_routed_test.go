package aidoor

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/database"
	_ "modernc.org/sqlite"
)

func TestKeyStoreUsesRequestRoutedPool(t *testing.T) {
	primaryPath := filepath.Join(t.TempDir(), "primary.db")
	primary, err := sql.Open("sqlite", primaryPath)
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()
	if _, err := primary.Exec(`CREATE TABLE ai_gateway_run_operations (
		operation_id TEXT PRIMARY KEY, key_id TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := primary.Exec(`INSERT INTO ai_gateway_run_operations(operation_id,key_id) VALUES('primary-op','key-1')`); err != nil {
		t.Fatal(err)
	}

	routed, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: primaryPath})
	if err != nil {
		t.Fatal(err)
	}
	defer routed.Close()
	leaseID := "aidoor-key-store-routing"
	testPath := filepath.Join(t.TempDir(), "lease.db")
	if err := routed.InstallTestPool(context.Background(), testPath, leaseID, 0); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := routed.ClearTestPool(leaseID); err != nil {
			t.Errorf("clear test pool: %v", err)
		}
	}()
	if _, err := routed.ExecContext(database.WithTestMode(context.Background()), `CREATE TABLE ai_gateway_run_operations (
		operation_id TEXT PRIMARY KEY, key_id TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := routed.ExecContext(database.WithTestMode(context.Background()), `INSERT INTO ai_gateway_run_operations(operation_id,key_id) VALUES('lease-op','key-2')`); err != nil {
		t.Fatal(err)
	}

	store := KeyStore{DB: routed}
	if found, err := store.IsGatewayRun(database.WithTestMode(context.Background()), "lease-op", Key{ID: "key-2"}); err != nil || !found {
		t.Fatalf("test lease lookup = %v, %v; want found", found, err)
	}
	if found, err := store.IsGatewayRun(context.Background(), "primary-op", Key{ID: "key-1"}); err != nil || !found {
		t.Fatalf("primary lookup = %v, %v; want found", found, err)
	}
	if found, err := store.IsGatewayRun(database.WithTestMode(context.Background()), "primary-op", Key{ID: "key-1"}); err != nil || found {
		t.Fatalf("test lease saw primary operation = %v, %v; want isolated", found, err)
	}
}
