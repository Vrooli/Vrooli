package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAtomicReplaceFilePreservesTargetOnSuccess(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "app")
	staged := filepath.Join(root, "staged")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := AtomicReplace(staged, target); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Fatalf("target = %q, want new", got)
	}
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatalf("staged artifact still exists: %v", err)
	}
}

func TestAtomicReplaceDirectoryReplacesCompleteTree(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "dist")
	staged := filepath.Join(root, "stage")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "index.html"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(staged, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staged, "index.html"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staged, "assets.js"), []byte("asset"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AtomicReplace(staged, target); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(target, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Fatalf("index.html = %q, want new", got)
	}
	if _, err := os.Stat(filepath.Join(target, "assets.js")); err != nil {
		t.Fatalf("new tree missing assets.js: %v", err)
	}
}

func TestWriteFileAtomicReplacesExistingFile(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "nested", "state.json")
	if err := WriteFileAtomic(destination, []byte("first\n"), 0o600); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := WriteFileAtomic(destination, []byte("second\n"), 0o640); err != nil {
		t.Fatalf("replace write: %v", err)
	}
	content, err := os.ReadFile(destination)
	if err != nil || string(content) != "second\n" {
		t.Fatalf("content = %q, %v", content, err)
	}
	info, err := os.Stat(destination)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v, %v", info, err)
	}
}

func TestInstallFileAtomicCopiesAndReplaces(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	if err := os.WriteFile(source, []byte("payload\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(dir, "nested", "target")
	if err := InstallFileAtomic(source, destination, 0o700); err != nil {
		t.Fatalf("first install: %v", err)
	}
	if err := os.WriteFile(source, []byte("replacement\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InstallFileAtomic(source, destination, 0o700); err != nil {
		t.Fatalf("replace install: %v", err)
	}
	content, err := os.ReadFile(destination)
	if err != nil || string(content) != "replacement\n" {
		t.Fatalf("content = %q, %v", content, err)
	}
}
