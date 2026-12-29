package restores

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"data-backup-manager/internal/makeway"
)

func TestHashingTellsHowMuchItRead(t *testing.T) {
	dir := t.TempDir()
	for name, size := range map[string]int{"a": 100_000, "b": 23} {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var hashed atomic.Int64
	if _, err := checksumDir(t.Context(), dir, &hashed); err != nil || hashed.Load() != 100_023 {
		t.Fatalf("read %d bytes, %v; want 100023", hashed.Load(), err)
	}
}

// Reading a copy again and removing it are the longest parts of a verification
// that no command of kopia does.
func TestHashingEndsAndRemovingWaitsForABackup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), verifyScratchPrefix+"x")
	sealed := filepath.Join(dir, "sealed") // Restored copies keep such folders.
	if err := os.MkdirAll(sealed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sealed, "a"), make([]byte, 1000), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sealed, 0o500); err != nil {
		t.Fatal(err)
	}
	disks := makeway.New()
	reading, end := disks.Background(t.Context(), "usb")
	defer end()
	release := disks.Backup("usb")
	var hashed atomic.Int64
	if _, err := checksumDir(reading, dir, &hashed); err == nil || hashed.Load() != 0 {
		t.Fatalf("it read %d bytes during a backup: %v", hashed.Load(), err)
	}
	done := make(chan error, 1)
	go func() {
		done <- removeScratchTree(dir, func() error { return disks.Wait(t.Context(), "usb") })
	}()
	select {
	case err := <-done:
		t.Fatalf("it removed files during a backup: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
}
