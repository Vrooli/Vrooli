package studio

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestLedgerRootsStartAtTheRuntimeHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("WEB_STUDIO_LEDGER_ROOTS", "")
	want := []string{filepath.Join(home, ".vrooli")}
	if got := ledgerRoots(""); !slices.Equal(got, want) {
		t.Fatalf("roots = %v, want %v", got, want)
	}
}
