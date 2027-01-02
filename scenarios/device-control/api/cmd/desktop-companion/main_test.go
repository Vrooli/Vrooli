package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCompanionUsesOnlyPrivateDisplayConfiguration(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "desktop.json")
	if err := os.WriteFile(cfg, []byte(`{"display_id":"main"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if id, err := readDisplay(cfg); err != nil || id != "main" {
		t.Fatalf("display=%q error=%v", id, err)
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(cfg, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := readDisplay(alias); err == nil {
		t.Fatal("symlink accepted")
	}
	if err := os.Chmod(cfg, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readDisplay(cfg); err == nil {
		t.Fatal("public configuration accepted")
	}
}
