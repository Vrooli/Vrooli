//go:build !windows

package setupprivilege

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThePasswordIsAskedByARealCommandAndNeverOfTheAdministrator(t *testing.T) {
	t.Setenv("VROOLI_NONINTERACTIVE", "")
	dir := t.TempDir()
	said := filepath.Join(dir, "said")
	sudo := "#!/bin/sh\necho \"$*\" >> " + said + "\necho wrong password >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte(sudo), 0o700); err != nil { // #nosec G306 -- a stand-in program.
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	var out strings.Builder
	if err := askPassword(t.Context(), 0, &out); err != nil {
		t.Errorf("the administrator was asked: %v", err)
	}
	if _, err := os.Stat(said); err == nil {
		t.Error("sudo ran for the administrator, who may not have it")
	}
	if err := askPassword(t.Context(), 1000, &out); err == nil || !strings.Contains(out.String(), "wrong password") {
		t.Errorf("a refused password must stop it and be seen: %v, %q", err, out.String())
	}
	if got, _ := os.ReadFile(said); string(got) != "-- env true\n" { // #nosec G304 -- written above.
		t.Errorf("sudo was given %q; -v would ask where no password is needed", got)
	}
}
