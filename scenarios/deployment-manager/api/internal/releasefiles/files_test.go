package releasefiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfinedReadAndPrivateReplacement(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "source")
	if err := os.WriteFile(outside, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "app")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip(err)
	}
	if _, err := Read(dir, link); err == nil {
		t.Fatal("escaped through symlink")
	}
	if _, err := Read(dir, outside); err == nil {
		t.Fatal("accepted external file")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := Install(root, "app", strings.NewReader("new"), true); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "old" {
		t.Fatal(string(b), err)
	}
	if fi, err := root.Stat("app"); err != nil || fi.Mode().Perm() != 0700 {
		t.Fatal(fi, err)
	}
}
