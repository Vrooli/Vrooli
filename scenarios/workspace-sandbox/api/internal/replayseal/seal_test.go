package replayseal

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSealSnapshotAndDetectTamper(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "pkg"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pkg", "fix.go"), []byte("package pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "snapshot")
	t.Cleanup(func() {
		_ = filepath.WalkDir(dest, func(path string, d os.DirEntry, err error) error {
			if err == nil {
				if d.IsDir() {
					_ = os.Chmod(path, 0o700)
				} else {
					_ = os.Chmod(path, 0o600)
				}
			}
			return nil
		})
	})
	m, err := Seal(root, dest, "case-1", RoleReference)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Entries) != 1 || m.Entries[0].Path != "pkg/fix.go" || m.Digest == "" {
		t.Fatalf("unexpected seal manifest: %+v", m)
	}
	if err := Verify(dest, m); err != nil {
		t.Fatalf("fresh snapshot did not verify: %v", err)
	}
	// Simulate an owner-level tamper by restoring write permission.
	file := filepath.Join(dest, "pkg", "fix.go")
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("package tampered\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Verify(dest, m); !errors.Is(err, ErrTampered) {
		t.Fatalf("Verify error = %v, want ErrTampered", err)
	}
}

func TestSealRejectsSymlinksAndExistingDestination(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink("elsewhere", filepath.Join(root, "link")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Seal(root, filepath.Join(t.TempDir(), "snapshot"), "case-1", RoleSource); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("symlink seal error = %v, want ErrInvalidInput", err)
	}
	dest := filepath.Join(t.TempDir(), "existing")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Seal(t.TempDir(), dest, "case-1", RoleSource); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("existing destination error = %v, want ErrInvalidInput", err)
	}
}

func TestSealRejectsOverlappingSourceAndDestination(t *testing.T) {
	root := t.TempDir()
	if _, err := Seal(root, filepath.Join(root, "snapshot"), "case-1", RoleSource); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("overlapping path error = %v, want ErrInvalidInput", err)
	}
}

func TestSealRejectsReservedManifestPathInSource(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, manifestName), []byte("source data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Seal(root, filepath.Join(t.TempDir(), "snapshot"), "case-1", RoleSource); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("reserved manifest path error = %v, want ErrInvalidInput", err)
	}
}

func TestVerifyRejectsInvalidAndDuplicateManifestEntries(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fix.go"), []byte("package sample\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "snapshot")
	manifest, err := Seal(root, destination, "case-manifest-bounds", RoleCandidate)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = removeSealedTree(destination) })
	for name, mutate := range map[string]func(*Manifest){
		"negative size":   func(m *Manifest) { m.Entries[0].Size = -1 },
		"over-limit size": func(m *Manifest) { m.Entries[0].Size = MaxSnapshotBytes + 1 },
		"duplicate path":  func(m *Manifest) { m.Entries = append(m.Entries, m.Entries[0]) },
	} {
		invalid := manifest
		invalid.Entries = append([]Entry(nil), manifest.Entries...)
		mutate(&invalid)
		invalid.Digest, err = digestManifest(invalid)
		if err != nil {
			t.Fatalf("%s digest: %v", name, err)
		}
		if err := Verify(destination, invalid); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s Verify error = %v, want ErrInvalidInput", name, err)
		}
	}
}
