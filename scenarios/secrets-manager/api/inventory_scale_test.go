package main

import (
	"context"
	"database/sql/driver"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"modernc.org/sqlite"
	"secrets-manager-api/internal/vault"
)

// Exit the test child inside the real item update transaction, after both
// history and payload writes, before either can commit.
// [REQ:SEC-DURABLE-001]
func TestThousandLoginsSurviveInterruptedSave(t *testing.T) {
	const crashCode = 82
	const marker = "PHERKAD_TEST_CRASH_ITEM"
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	ctx := context.Background()
	open := func(path string) *PasswordManager {
		db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: "file:" + path, MaxOpenConns: 1, MaxIdleConns: 1})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return newPasswordManager(db)
	}
	input := createItemInput{Type: "login", Name: "Updated", Username: "synthetic", URI: "https://example.test", Fields: map[string]string{"password": "next"}}
	if id := os.Getenv(marker); id != "" {
		sqlite.MustRegisterScalarFunction("interrupt_test_save", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
			os.Exit(crashCode)
			return nil, nil
		})
		p := open(filepath.Join(os.Getenv("TMPDIR"), "invented.sqlite"))
		if _, err := p.db.ExecContext(ctx, `CREATE TEMP TRIGGER interrupt_save AFTER UPDATE ON pm_items BEGIN SELECT interrupt_test_save(); END`); err != nil {
			t.Fatal(err)
		}
		_, err := p.updateItem(ctx, "local", "personal", "owner", id, 1, input)
		t.Fatalf("did not interrupt update: %v", err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "invented.sqlite")
	p := open(path)
	if _, err := p.db.ExecContext(ctx, vault.Schema()); err != nil {
		t.Fatal(err)
	}
	if err := p.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	// Avoid 2,000 fsyncs during fixture construction. Restore durable
	// writes before the lock, measurements and simulated process crash.
	if _, err := p.db.ExecContext(ctx, `PRAGMA synchronous=OFF`); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 1000; n++ {
		_, err := p.createItem(ctx, "local", "personal", "owner", "", createItemInput{Type: "login", Name: fmt.Sprintf("Invented_%04d", n), Username: "synthetic", URI: "https://example.test", Fields: map[string]string{"password": fmt.Sprintf("fixture-%04d", n)}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.db.ExecContext(ctx, `PRAGMA synchronous=FULL`); err != nil {
		t.Fatal(err)
	}
	if err := p.lock(ctx, "local", "personal", true); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := p.verifyPassphrase(fixturePassphrase); err != nil {
		t.Fatal(err)
	}
	if err := p.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	t.Logf("unlock (test bcrypt cost) %s", time.Since(start))
	start = time.Now()
	items, err := p.listItems(ctx, "local", "personal", "invented_0999", false, 1, 100)
	if err != nil || len(items) != 1 {
		t.Fatalf("search: %d %v", len(items), err)
	}
	t.Logf("search %s", time.Since(start))
	id := items[0].ID
	if err := p.db.Close(); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestThousandLoginsSurviveInterruptedSave$")
	child.Env = append(os.Environ(), marker+"="+id, "TMPDIR="+dir)
	out, err := child.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != crashCode {
		t.Fatalf("interruption: %v %s", err, out)
	}
	p = open(path)
	all, err := p.exportItems(ctx, "local", "personal", nil, true)
	if err != nil || len(all) != 1000 {
		t.Fatalf("post-crash inventory: %d %v", len(all), err)
	}
	history, err := p.listHistory(ctx, "local", "personal", id)
	if err != nil || len(history) != 0 {
		t.Fatalf("uncommitted history: %v %v", history, err)
	}
	start = time.Now()
	saved, err := p.updateItem(ctx, "local", "personal", "owner", id, 1, input)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("save %s", time.Since(start))
	restored, err := p.restoreVersion(ctx, "local", "personal", "owner", id, 1, saved.Revision)
	if err != nil || restored.Revision != 3 || restored.Name != "Updated" {
		t.Fatalf("restore: %+v %v", restored, err)
	}
	result, err := p.exportItems(ctx, "local", "personal", []string{id}, true)
	if err != nil || len(result) != 1 || result[0].Fields["password"] != "fixture-0999" {
		t.Fatal("original value did not survive")
	}
	if _, err := p.restoreVersion(ctx, "local", "personal", "owner", id, 1, 2); !errors.Is(err, errItemConflict) {
		t.Fatal("accepted stale restore")
	}
	input.URI = "https://other.test"
	if _, err := p.updateItem(ctx, "local", "personal", "owner", id, 3, input); err != nil {
		t.Fatal(err)
	}
	if _, err := p.restoreVersion(ctx, "local", "personal", "owner", id, 1, 4); err == nil {
		t.Fatal("moved stored credentials to another site")
	}
}
