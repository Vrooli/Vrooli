package main

import (
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"secrets-manager-api/internal/vault"

	"github.com/vrooli/api-core/database"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// privateVaultKeyStore gives the test its own encrypted credential file.
func privateVaultKeyStore(t *testing.T) func() string {
	t.Helper()
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", "")
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(t.TempDir(), "credentials.enc"), "private-test-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	previous := openVaultKeyAuthority
	openVaultKeyAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { openVaultKeyAuthority = previous })
	return func() string {
		value, _ := authority.Resolve(credentialauthority.Identity("vrooli/secrets-manager/vault"), "encryption-key")
		return value
	}
}

func emptyVaultDB(t *testing.T) *database.RoutedDB {
	t.Helper()
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: "file:" + filepath.Join(t.TempDir(), "vault.sqlite"), MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(context.Background(), vault.Schema()); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestVaultKeyIsMadeOnceForAnEmptyVault(t *testing.T) {
	stored := privateVaultKeyStore(t)
	db := emptyVaultDB(t)
	first, err := makeVaultKey(db)
	if err != nil {
		t.Fatal(err)
	}
	if key, err := base64.RawStdEncoding.DecodeString(first); err != nil || len(key) != 32 {
		t.Fatalf("made a key of %d bytes (error %v), want 32", len(key), err)
	}
	second, err := makeVaultKey(db)
	if err != nil || second != first || stored() != first {
		t.Fatalf("the key was not kept (error %v)", err)
	}
}

func TestVaultWithSealedItemsAndNoKeyGetsNoNewOne(t *testing.T) {
	stored := privateVaultKeyStore(t)
	db := emptyVaultDB(t)
	if _, err := db.ExecContext(context.Background(), `INSERT INTO pm_export_handles(id,workspace_id,vault_id,format,capability_digest,encrypted_payload,expires_at) VALUES('e','local','personal','env','d','sealed-with-an-older-key',CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	_, err := makeVaultKey(db)
	if !errors.Is(err, errVaultKeyMissing) || !strings.Contains(err.Error(), "set up with an older key") {
		t.Fatalf("error = %v, want the plain sentence about the older key", err)
	}
	if stored() != "" {
		t.Fatal("a new key was stored for a vault that needs its older one")
	}
}
