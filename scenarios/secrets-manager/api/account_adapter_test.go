package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
)

// [REQ:SEC-MAINT-001]
func TestAccountAdapterPinsOriginItemAndForms(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_ORIGIN", "")
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_CODE", "")
	item := VaultItem{ID: "item", Type: "login", Username: "invented", URI: "https://example.invalid/login", VaultID: "personal"}
	profile := fixtureAccountAdapter("https://example.invalid")
	profile.Workspace = "local"
	profile.ItemID = item.ID
	profile.Username = item.Username
	profile.Vault = item.VaultID
	delete(profile.Forms, "close_account")
	install := func() {
		raw, err := json.Marshal(profile)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("SECRETS_MANAGER_ACCOUNT_ADAPTER", string(raw))
	}
	install()
	a := adapterFor("local", item)
	if !a.supports("rotate_password") || !a.supports("enable_totp") || a.supports("close_account") {
		t.Fatal("operation scope changed")
	}
	other := item
	other.ID = "other"
	if adapterFor("other", item).Origin != "" || adapterFor("local", other).Origin != "" {
		t.Fatal("cross-scope profile")
	}
	other = item
	other.Username = "someone"
	if adapterFor("local", other).Origin != "" {
		t.Fatal("profile applied to other account")
	}
	other = item
	other.URI = "https://different.invalid"
	if adapterFor("local", other).Origin != "" {
		t.Fatal("profile applied to other host")
	}
	for _, path := range []string{"//other.invalid", "/../shadow", "/submit?return=/", "https://example.invalid"} {
		form := profile.Forms["login"]
		form.Path = path
		profile.Forms["login"] = form
		install()
		if adapterFor("local", item).Origin != "" {
			t.Errorf("accepted path %s", path)
		}
	}
}

// [REQ:SEC-RECOVERY-001]
// [REQ:SEC-KEY-001]
// [REQ:SEC-MAINT-001]
func TestRecoveredRotationDoesNotResubmitSiteChange(t *testing.T) {
	ctx := context.Background()
	p := newPasswordManager(openWorkspaceSecurityDB(t))
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_ORIGIN", "https://invented.test")
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_CODE", "")
	if err := p.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	item, err := p.createItem(ctx, "local", "personal", "owner", "", createItemInput{Type: "login", Name: "Invented", Username: "invented", URI: "https://invented.test", Fields: map[string]string{"password": "old-invented"}})
	if err != nil {
		t.Fatal(err)
	}
	stage, err := p.rotate(ctx, "local", "owner", "personal", item.ID, rotationInput{Action: "stage", Revision: 1, Password: "next-invented"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	key, err := p.createItem(ctx, "local", "personal", "owner", "", createItemInput{Type: "api_credential", Name: "Example key", Fields: map[string]string{"token": "invented"}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := p.keyBudget(ctx, "local", key.ID, &keyLimit{Limit: 900000, Cost: 125000}, now); err != nil {
		t.Fatal(err)
	}
	if err := p.reserveKeyUse(ctx, "local", key.ID, now); err != nil {
		t.Fatal(err)
	}
	// Take a complete consistent SQLite image including pending encrypted rows.
	snapshot := filepath.Join(t.TempDir(), "restored.sqlite")
	if _, err := p.db.ExecContext(ctx, `VACUUM INTO $1`, snapshot); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: "file:" + snapshot, MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	recovered := newPasswordManager(db)
	schema := func(pool *database.RoutedDB) []string {
		rows, err := pool.QueryContext(ctx, `SELECT sql FROM sqlite_master WHERE type='table' AND name GLOB 'pm_*' ORDER BY name`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var tables []string
		for rows.Next() {
			var statement string
			if err := rows.Scan(&statement); err != nil {
				t.Fatal(err)
			}
			tables = append(tables, statement)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return tables
	}
	if !reflect.DeepEqual(schema(db), schema(p.db)) {
		t.Fatal("restored vault schema drift")
	}
	budget, err := recovered.keyBudget(ctx, "local", key.ID, nil, now)
	if err != nil || budget.Limit != 900000 || budget.Cost != 125000 || budget.Reserved != 125000 || budget.Day != now.Format(time.DateOnly) {
		t.Fatal("incomplete restored daily budget")
	}

	// The external site advanced between the snapshot and restore.
	site := &inventedAccountSite{accepted: "next-invented"}
	recovered.SetTrustedBrowserExecutor(site)
	if _, err := recovered.activateRecovery(ctx, "local", "owner", 1); err != nil {
		t.Fatal(err)
	}
	if err := recovered.reserveKeyUse(ctx, "local", key.ID, now); !errors.Is(err, errDailyLimit) {
		t.Fatalf("restore reopened today's budget: %v", err)
	}
	if err := recovered.reserveKeyUse(ctx, "local", key.ID, time.Now().UTC().Add(24*time.Hour)); err != nil {
		t.Fatalf("tomorrow's budget did not renew: %v", err)
	}
	if err := recovered.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	status, err := recovered.rotate(ctx, "local", "owner", "personal", item.ID, rotationInput{}, nil)
	if err != nil || status.ID != stage.ID || status.Status != "unconfirmed" {
		t.Fatalf("recovered candidate: %v %v", status, err)
	}
	result, err := recovered.rotate(ctx, "local", "owner", "personal", item.ID, rotationInput{Action: "verify", Revision: 1}, nil)
	if err != nil || result.Status != "verified" || site.opened != 1 || site.changes != 0 {
		t.Fatalf("unexpected resubmission: %v %v", result, err)
	}
}
