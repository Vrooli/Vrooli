package repocontract

import (
	"path/filepath"
	"testing"
)

func TestInstalledProgramIsWhereTheContractSays(t *testing.T) {
	home := t.TempDir()
	bin, err := RuntimeHomeEntryPath(home, HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := InstalledProgram(home, "vrooli"), filepath.Join(bin, "vrooli"); got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if got := InstalledProgram(" ", "vrooli"); got != "" {
		t.Errorf("without a home: %q", got)
	}
}
