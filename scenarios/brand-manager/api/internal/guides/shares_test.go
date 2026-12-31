package guides

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExpiryDoesNotDependOnAnotherShare(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	shares := Shares{Root: func() (string, error) { return dir, nil }, Now: func() time.Time { return now }}
	id, err := shares.Save(Snapshot{Text: "original"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "shares", id)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	now = info.ModTime().Add(30*24*time.Hour - time.Nanosecond)
	if g, err := shares.Load(id); err != nil || g.Text != "original" {
		t.Fatalf("valid link: %+v %v", g, err)
	}
	now = now.Add(time.Nanosecond)
	if _, err := shares.Load(id); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expired link: %v", err)
	}
	if _, err := shares.Save(Snapshot{Text: "new"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("expired snapshot retained")
	}
}

func TestRestoredIconMustStillBePNG(t *testing.T) {
	dir := t.TempDir()
	shares := Shares{Root: func() (string, error) { return dir, nil }, Now: time.Now}
	id, err := shares.Save(Snapshot{Text: "original"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shares", id), []byte(`{"text":"changed","icon":"https://example.invalid/photo"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := shares.Load(id); !errors.Is(err, ErrInvalidIcon) {
		t.Fatalf("unexpected result %v", err)
	}
}
