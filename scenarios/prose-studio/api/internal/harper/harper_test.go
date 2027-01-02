package harper

import (
	"encoding/hex"
	"path/filepath"
	"testing"
)

func TestReleasePins(t *testing.T) {
	for _, host := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"} {
		r := releases[host]
		sum, err := hex.DecodeString(r.SHA256)
		if r.Target == "" || len(sum) != 32 || err != nil {
			t.Errorf("invalid release pin for %s", host)
		}
	}
}

func TestLookupUsesUserDataHomeAndFallsBackToPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	r, dest, err := Managed()
	if err != nil {
		t.Skip(err)
	}
	want := filepath.Join(home, ".local", "share", "prose-studio", "harper", Version, r.Target, Name)
	if dest != want || Binary() != Name {
		t.Fatalf("expected %s while absent, destination %s, got %s and %s", Name, want, Binary(), dest)
	}
}
