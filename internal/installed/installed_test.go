package installed

import (
	"os"
	"path/filepath"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func place(t *testing.T, folder, name string) string {
	t.Helper()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, name)
	if err := os.WriteFile(path, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func entry(t *testing.T, home, key string) string {
	t.Helper()
	path, err := repocontract.RuntimeHomeEntryPathAtRoot(home, key)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOnlyTheInstalledControlPlaneOwnsItsHome(t *testing.T) {
	home, other := t.TempDir(), t.TempDir()
	bin := entry(t, home, repocontract.HomeKeyBin)
	record := entry(t, home, repocontract.HomeKeyRuntimeDB)
	place(t, filepath.Dir(record), filepath.Base(record))
	theirs := entry(t, other, repocontract.HomeKeyRuntimeDB)
	place(t, filepath.Dir(theirs), filepath.Base(theirs))

	for _, test := range []struct {
		what, program string
		want          bool
	}{
		{"the installed command", place(t, bin, "vrooli"), true},
		{"the installed command on Windows", place(t, bin, "vrooli.exe"), true},
		{"the installed API", place(t, bin, "vrooli-api"), true},
		{"an app's own program in the same folder", place(t, bin, "vrooli-autoheal"), false},
		{"a build from a checkout", place(t, filepath.Join(t.TempDir(), ".vrooli", "build"), "vrooli"), false},
		{"a checkout with a bin folder of its own", place(t, filepath.Join(t.TempDir(), ".vrooli", "bin"), "vrooli"), false},
		{"the command of another home", place(t, entry(t, other, repocontract.HomeKeyBin), "vrooli"), false},
	} {
		of, err := homeOf(test.program)
		if err != nil {
			t.Fatal(err)
		}
		got := false
		if of != "" {
			if got, err = ownsEntry(of, repocontract.HomeKeyRuntimeDB, record); err != nil {
				t.Fatal(err)
			}
		}
		if got != test.want {
			t.Errorf("%s: owns = %v, want %v", test.what, got, test.want)
		}
	}
}

func TestATestProgramIsNotInstalled(t *testing.T) {
	if owns, err := OwnsUserHome(); err != nil || owns {
		t.Fatalf("OwnsUserHome = %v, %v", owns, err)
	}
}
