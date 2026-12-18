package bootscratch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoverPreviousBootAdoptionScratch(t *testing.T) {
	const markerName = ".stray-adopt-owner.json"
	root := t.TempDir()
	current := Identity{Machine: "11111111-1111-1111-1111-111111111111", Boot: "22222222-2222-2222-2222-222222222222"}
	old := Identity{Machine: current.Machine, Boot: "33333333-3333-3333-3333-333333333333"}
	foreign := Identity{Machine: "44444444-4444-4444-4444-444444444444", Boot: old.Boot}
	makeDir := func(name string, owner *Identity) string {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
		if owner != nil {
			if err := Mark(p, markerName, *owner); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(p, "input"), []byte("media"), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	base := ".stray-adopt-aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa-"
	stale := makeDir(base+"stale", &old)
	alternateCurrent := Identity{Machine: current.Machine, Boot: strings.ReplaceAll(current.Boot, "-", "")}
	keep := []string{makeDir(base+"current", &current), makeDir(base+"current-alternate", &alternateCurrent), makeDir(base+"foreign", &foreign), makeDir(base+"legacy", nil), makeDir("unrelated", &old), makeDir(".stray-adopt-not-a-uuid-x", &old)}
	bad := makeDir(base+"bad", nil)
	if err := os.WriteFile(filepath.Join(bad, markerName), []byte(`{"machine":"`+current.Machine+`","boot":"garbage"}`), 0600); err != nil {
		t.Fatal(err)
	}
	keep = append(keep, bad)
	markerLink := makeDir(base+"marker-link", nil)
	if err := os.Symlink(filepath.Join(stale, markerName), filepath.Join(markerLink, markerName)); err == nil {
		keep = append(keep, markerLink)
	}
	dirLink := filepath.Join(root, base+"dir-link")
	if err := os.Symlink(stale, dirLink); err == nil {
		keep = append(keep, dirLink)
	}
	n, err := RecoverPreviousBoot(root, ".stray-adopt-", markerName, current)
	if err != nil || n != 1 {
		t.Fatalf("recovery count=%d err=%v", n, err)
	}
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Fatalf("old scratch still present: %v", err)
	}
	for _, path := range keep {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("preserved path %s: %v", path, err)
		}
	}
	n, err = RecoverPreviousBoot(root, ".stray-adopt-", markerName, current)
	if err != nil || n != 0 {
		t.Fatalf("repeat recovery count=%d err=%v", n, err)
	}
}

func TestRecoverRejectsInvalidCurrentIdentity(t *testing.T) {
	root := t.TempDir()
	if _, err := RecoverPreviousBoot(root, ".stray-adopt-", ".owner", Identity{Machine: "11111111-1111-1111-1111-111111111111", Boot: "bad"}); err == nil {
		t.Fatal("invalid current identity must not authorize cleanup")
	}
}
