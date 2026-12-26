package main

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"testing"

	"secrets-manager-api/internal/vault"

	"github.com/vrooli/api-core/database"
)

// TestACardSurvivesCreateAndUpdateInSQLite exercises the card rules through a
// real database, including the update path that now also writes the dial.
func TestACardSurvivesCreateAndUpdateInSQLite(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: "file:" + filepath.Join(t.TempDir(), "card.sqlite"), MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, vault.Schema()); err != nil {
		t.Fatal(err)
	}
	manager := newPasswordManager(db)
	if _, err := manager.ensureVault(ctx, "workspace-a", "personal"); err != nil {
		t.Fatal(err)
	}
	if err := manager.lock(ctx, "workspace-a", "personal", false); err != nil {
		t.Fatal(err)
	}

	card, err := manager.createItem(ctx, "workspace-a", "personal", "owner-a", "card-db-1", cardInput(nil))
	if err != nil {
		t.Fatal(err)
	}
	if card.Who != "only_me" || !card.ActsForYou {
		t.Fatalf("card = %+v", card)
	}

	updated, err := manager.updateItem(ctx, "workspace-a", "personal", "owner-a", card.ID, card.Revision, createItemInput{Type: "card", Name: "Visa updated", Fields: map[string]string{"number": "4242424242424242", "expiry": "01/30"}})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Visa updated" || updated.Revision != 2 || updated.Who != "only_me" || !updated.ActsForYou {
		t.Fatalf("updated card = %+v", updated)
	}
}
