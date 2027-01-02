package credentials

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/testenv"
)

// The recovery sheet is `recovery export --all`: it carries the password of a
// change that was cut off.
func TestExportAllCarriesAnUnfinishedPasswordChange(t *testing.T) {
	authority, err := credentialauthority.NewAuthority(testenv.NewCredentialStore(securestore.ErrNotFound))
	if err != nil {
		t.Fatal(err)
	}
	previous := credentialauthority.DefaultAuthority
	credentialauthority.DefaultAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { credentialauthority.DefaultAuthority = previous })
	for _, field := range []string{"password", "password-next"} {
		if err := authority.Put("vrooli/postgres", field, "value-of-"+field); err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := os.ReadFile(filepath.Join("..", "..", "..", "resources", "postgres", "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "resources", "postgres", "resource.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, manifest, 0o600); err != nil {
		t.Fatal(err)
	}

	bundle := filepath.Join(t.TempDir(), "bundle")
	const passphrase = "a-long-recovery-passphrase"
	var out bytes.Buffer
	err = (&Service{}).ExportRecovery(t.Context(), root, &out, &out, RecoveryExportOptions{All: true, Output: bundle, Format: "json"}, strings.NewReader(passphrase+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	inside, err := credentialauthority.InspectRecovery(raw, passphrase)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range inside.Entries {
		if entry.Field == "password-next" {
			return
		}
	}
	t.Fatalf("not carried: %v", inside.Entries)
}
