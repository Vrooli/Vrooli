package main

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"testing"
	"time"

	"secrets-manager-api/internal/vault"

	"github.com/vrooli/api-core/database"
)

// TestCheckupReadsPersistedItemsInSQLite proves Checkup reaches a real
// database: it decrypts the persisted payloads and finds the shared password.
// [REQ:SEC-CHECKUP-001]
func TestCheckupReadsPersistedItemsInSQLite(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: "file:" + filepath.Join(t.TempDir(), "checkup.sqlite"), MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), vault.Schema()); err != nil {
		t.Fatal(err)
	}

	manager := newPasswordManager(db)
	ctx := context.Background()
	if _, err := manager.ensureVault(ctx, "workspace-a", "personal"); err != nil {
		t.Fatal(err)
	}
	if err := manager.lock(ctx, "workspace-a", "personal", false); err != nil {
		t.Fatal(err)
	}
	first, err := manager.createItem(ctx, "workspace-a", "personal", "owner-a", "c1", createItemInput{Type: "login", Name: "Notion", Fields: map[string]string{"password": "shared-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.createItem(ctx, "workspace-a", "personal", "owner-a", "c2", createItemInput{Type: "login", Name: "Figma", Fields: map[string]string{"password": "shared-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.createItem(ctx, "workspace-a", "personal", "owner-a", "c3", createItemInput{Type: "login", Name: "GitHub", Fields: map[string]string{"password": "unique-secret"}}); err != nil {
		t.Fatal(err)
	}

	report, err := manager.runCheckup(ctx, "workspace-a", "personal")
	if err != nil {
		t.Fatal(err)
	}
	if report.Scanned != 3 || len(report.ReusedPasswords) != 1 || report.ReusedPasswords[0].Count != 2 {
		t.Fatalf("report = %+v", report)
	}
	got := report.ReusedPasswords[0].ItemIDs
	if !(len(got) == 2 && ((got[0] == first.ID && got[1] == second.ID) || (got[0] == second.ID && got[1] == first.ID))) {
		t.Fatalf("group ids = %v, want {%s %s}", got, first.ID, second.ID)
	}
}

// [REQ:SEC-CHECKUP-001]
func TestCheckupPasswordAgeSurvivesEditsAndMigration(t *testing.T) {
	t.Run("memory", func(t *testing.T) { exercisePasswordAge(t, newPasswordManager(nil), nil) })
	t.Run("sqlite", func(t *testing.T) {
		p := sqliteJobManager(t)
		exercisePasswordAge(t, p, func() error { return initializeDesktopSchema(t.Context(), p.db.Primary()) })
	})
	t.Run("postgres", func(t *testing.T) {
		t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
		ctx := t.Context()
		db, err := database.Open(ctx, database.Config{Driver: database.DriverPostgres, DSN: isolatedPostgresDSN(t), MaxOpenConns: 3})
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		migrate := func() error { return initializeVaultStorage(ctx, db.Primary(), database.DriverPostgres) }
		if err := migrate(); err != nil {
			t.Fatal(err)
		}
		p := newPasswordManager(db)
		if err := p.lock(ctx, "local", "personal", false); err != nil {
			t.Fatal(err)
		}
		exercisePasswordAge(t, p, migrate)
	})
}

func exercisePasswordAge(t *testing.T, p *PasswordManager, migrate func() error) {
	t.Helper()
	ctx := t.Context()
	item := seedCheckupItem(t, p, "Calendar", "old invented password")
	aged := time.Now().UTC().Add(-2 * oldPasswordWindow)
	if p.memory {
		record := p.items[item.ID]
		record.PasswordChangedAt = aged
		p.items[item.ID] = record
	} else {
		// Simulate a pre-migration record with no separate password timestamp.
		if _, err := p.db.ExecContext(ctx, `ALTER TABLE pm_items DROP COLUMN password_changed_at`); err != nil {
			t.Fatal(err)
		}
		if _, err := p.db.ExecContext(ctx, `UPDATE pm_items SET created_at=$1,updated_at=$1 WHERE id=$2`, aged.Format("2006-01-02 15:04:05"), item.ID); err != nil {
			t.Fatal(err)
		}
		if err := migrate(); err != nil {
			t.Fatal(err)
		}
	}
	check := func(wantOld bool) {
		t.Helper()
		if migrate != nil {
			if err := migrate(); err != nil {
				t.Fatal(err)
			}
			p = newPasswordManager(p.db)
			if err := p.lock(ctx, "local", "personal", false); err != nil {
				t.Fatal(err)
			}
		}
		report, err := p.runCheckup(ctx, "local", "personal")
		if err != nil {
			t.Fatal(err)
		}
		if report.Scanned != 1 || (len(report.OldPasswords) == 1 && report.OldPasswords[0] == item.ID) != wantOld {
			t.Fatalf("old = %v, want flagged = %t", report.OldPasswords, wantOld)
		}
	}
	edit := func(password string) {
		t.Helper()
		var err error
		item, err = p.updateItem(ctx, "local", "personal", "owner-a", item.ID, item.Revision, createItemInput{Type: "login", Name: "Personal calendar", Fields: map[string]string{"password": password, "notes": "metadata edit"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(true)
	edit("old invented password")
	check(true)
	edit("old invented password ")
	check(false)
}
