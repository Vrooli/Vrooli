package windowsguest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApprovedDriveWin32(t *testing.T) {
	host := WindowsHost{}
	for _, bad := range []string{"", "X:relative", "\\\\redacted-ui.invalid\\share", "\\\\?\\C:\\nonlocal"} {
		if _, err := host.DiskFree(bad); err == nil {
			t.Fatal("nonlocal or relative input was accepted")
		}
	}
	t.Log("relative and nonlocal forms refused")
	scratch := t.TempDir()
	before, err := host.DiskFree(scratch)
	if err != nil || before < 1 {
		t.Fatalf("approved volume baseline missing: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scratch, "sample"), []byte(strings.Repeat("a", 1024)), 0600); err != nil {
		t.Fatal("fixture failed")
	}
	used, err := host.DirectoryFootprint(scratch)
	if err != nil || used != 1024 {
		t.Fatalf("footprint mismatch: %v", err)
	}
	after, err := host.DiskFree(scratch)
	if err != nil || after < 1 {
		t.Fatalf("final measurement missing: %v", err)
	}
	t.Log("nonzero available capacity and exact 1024-byte synthetic footprint")
}
