package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopFilePreservesExistingUserCustomization(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, desktopLauncher)
	content := "[Desktop Entry]\nName=User's shortcut\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if err := writeDesktopFile(dir, desktopLauncher, "new content"); err == nil {
		t.Fatal("overwrote a user-owned shortcut")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != content {
		t.Fatalf("user shortcut changed (%q, %v)", got, err)
	}
}

func TestDesktopFileSupportsOwnedUpdates(t *testing.T) {
	dir := t.TempDir()
	for _, content := range []string{"first", "second"} {
		if err := writeDesktopFile(dir, desktopLauncher, content); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(filepath.Join(dir, desktopLauncher))
	if err != nil || !strings.EqualFold(string(got), desktopMarker+"second") {
		t.Fatalf("owned shortcut update failed (%q, %v)", got, err)
	}
}
