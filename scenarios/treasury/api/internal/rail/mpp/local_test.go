package mpp

import (
	"github.com/vrooli/api-core/database"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalOptIn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	exe := filepath.Join(home, "treasury-api")
	marker, binary, dir, err := LocalPaths(exe)
	if err != nil {
		t.Skip(err)
	}
	other, _, otherDir, _ := LocalPaths(filepath.Join(home, "fork", "treasury-api"))
	if marker == other || dir == otherDir {
		t.Fatal("install scope lost")
	}
	if b, _, err := localConfig(exe); err != nil || b != "" {
		t.Fatal("unexpected registration")
	}
	if err := os.MkdirAll(filepath.Dir(binary), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("untrusted"), 0700); err != nil {
		t.Fatal(err)
	}
	if ConfigureLocal(exe, true) == nil {
		t.Fatal("accepted wrong signer")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("created opt-in")
	}
	if err := ConfigureLocal(exe, false); err != nil {
		t.Fatal(err)
	}
}
func TestRejectBeforeDispatch(t *testing.T) {
	a := testAdapter(t)
	a.client = nil
	if _, err := a.Settle(database.WithTestMode(t.Context()), command()); err == nil {
		t.Fatal("test dispatch")
	}
	a.localSigner = "unknown"
	if _, err := a.Settle(t.Context(), command()); err == nil {
		t.Fatal("unverified signer")
	}
	a.localSigner = ""
	if err := os.Chmod(a.dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Settle(t.Context(), command()); err == nil {
		t.Fatal("public directory")
	}
}
