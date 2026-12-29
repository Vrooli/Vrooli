package storage

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsMigrationKeepsTheVerifiedCopyWhenAReaderBlocksCleanup(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source")
	dest := filepath.Join(t.TempDir(), "copy")
	if err := os.MkdirAll(filepath.Join(source, "空"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a record", "z record"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	expected, err := TreeDigest(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(filepath.Join(source, "z record"))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(reader)
	result, err := MigrateVerified("held reader", source, dest, true)
	if err == nil || !result.Verified {
		t.Fatalf("expected only source cleanup to fail, got %+v, %v", result, err)
	}
	if got, err := TreeDigest(t.Context(), dest); err != nil || got != expected {
		t.Fatalf("lost the verified copy on incomplete cleanup: %v", err)
	}
	partial, err := TreeDigest(t.Context(), source)
	if err != nil || result.SourcePreserved != (partial == expected) {
		t.Fatalf("source preservation reported incorrectly: %+v, %v", result, err)
	}
}
