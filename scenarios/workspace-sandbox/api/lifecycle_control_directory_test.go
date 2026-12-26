package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func TestLifecycleControlDirectoryUsesPrivateManagedRuntimeState(t *testing.T) {
	dir, err := lifecycleControlDirectory()
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	state, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		t.Fatal(err)
	}
	wantParent := filepath.Join(state, "workspace-sandbox")
	if filepath.Dir(dir) != wantParent || !strings.HasPrefix(filepath.Base(dir), "control-") {
		t.Fatalf("lifecycle control directory %q is outside managed state parent %q", dir, wantParent)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 {
		t.Fatalf("lifecycle control directory mode = %v, want private 0700 directory", info.Mode())
	}
}
