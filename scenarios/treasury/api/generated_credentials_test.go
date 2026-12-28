package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/database"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

func TestTreasuryMakesItsOwnSecretsOnceAndNotOverSignedMandates(t *testing.T) {
	setup := func(t *testing.T, mandates int) (*credentialauthority.Authority, *database.RoutedDB, func(string) string) {
		authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(t.TempDir(), "credentials.enc"), "private-test-passphrase")
		if err != nil {
			t.Fatal(err)
		}
		db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: "file:" + filepath.Join(t.TempDir(), "treasury.sqlite"), MaxOpenConns: 1, MaxIdleConns: 1})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		if _, err := db.ExecContext(context.Background(), `CREATE TABLE mandates (id TEXT)`); err != nil {
			t.Fatal(err)
		}
		for range mandates {
			if _, err := db.ExecContext(context.Background(), `INSERT INTO mandates VALUES ('m')`); err != nil {
				t.Fatal(err)
			}
		}
		return authority, db, func(field string) string {
			value, _ := authority.Resolve(credentialauthority.Identity("vrooli/treasury"), field)
			return value
		}
	}
	none := suppliedCredentials(func(string) string { return "" })

	authority, db, stored := setup(t, 0)
	if err := makeGeneratedCredentials(authority, db, none); err != nil {
		t.Fatal(err)
	}
	token, key := stored("operator-token"), stored("mandate-signing-key")
	if len(token) != 43 || len(key) != 43 || token == key {
		t.Fatal("first start did not store two different 32-byte secrets")
	}
	if err := makeGeneratedCredentials(authority, db, none); err != nil || stored("operator-token") != token || stored("mandate-signing-key") != key {
		t.Fatalf("second start changed a secret (error %v)", err)
	}

	authority, db, stored = setup(t, 1)
	err := makeGeneratedCredentials(authority, db, none)
	if err == nil || !strings.Contains(err.Error(), "signed with an older mandate-signing-key") {
		t.Fatalf("error = %v, want the plain sentence about the older key", err)
	}
	if stored("mandate-signing-key") != "" || stored("operator-token") == "" {
		t.Fatal("signed mandates must block only the signing key")
	}

	authority, db, stored = setup(t, 0)
	fromEnvironment := suppliedCredentials(func(name string) string {
		if name == "API_TOKEN" {
			return "chosen"
		}
		return ""
	})
	if err := makeGeneratedCredentials(authority, db, fromEnvironment); err != nil || stored("operator-token") != "" {
		t.Fatalf("a token was made although API_TOKEN serves as one (error %v)", err)
	}
}
