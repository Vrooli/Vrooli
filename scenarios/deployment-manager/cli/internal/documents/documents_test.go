package documents

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateExportReplacesPreviousInode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "manifest")
	if err := os.WriteFile(p, []byte("published"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, []byte("private")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(p); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	if b, err := Read(p); err != nil || string(b) != "private" {
		t.Fatal(string(b), err)
	}
}
