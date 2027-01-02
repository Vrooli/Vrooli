package components

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/applist"
)

func TestVerifiedApplicationFilesOnlyIncludeBoundInputs(t *testing.T) {
	repo, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	// The checkout contains a public verifier only. No release signature
	// or authority is required for an empty account layout.
	dir := filepath.Join(t.TempDir(), "catalog")
	sha, err := applist.StageDesktop(t.Context(), applist.DesktopStage{Root: repo, Out: dir, OS: "windows", Arch: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unrelated.tmp"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	names, err := VerifiedApplicationFiles(t.Context(), dir, sha, "windows", "amd64")
	if err != nil || !slices.Equal(names, []string{"desktop.v1.json", "install/vrooli-release.pub"}) {
		t.Fatalf("unexpected catalog %q: %v", names, err)
	}
	if _, err := VerifiedApplicationFiles(t.Context(), dir, sha, "linux", "amd64"); err == nil {
		t.Fatal("accepted another platform")
	}
	if _, err := VerifiedApplicationFiles(t.Context(), dir, strings.Repeat("0", 64), "windows", "amd64"); err == nil {
		t.Fatal("accepted an unpinned layout")
	}
	if err := os.WriteFile(filepath.Join(dir, "install", "vrooli-release.pub"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifiedApplicationFiles(t.Context(), dir, sha, "windows", "amd64"); err == nil {
		t.Fatal("accepted a changed release key")
	}
}
