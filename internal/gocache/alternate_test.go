package gocache

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenAlternateStoreRequiresExactInitializedNonDefaultRoot(t *testing.T) {
	if !auditSupported {
		t.Skip("alternate caches require Linux mount inspection")
	}
	parent := t.TempDir()
	makeCache := func(path string) string {
		t.Helper()
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "README"), []byte("This directory holds cached build artifacts from the Go build system.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	primary := makeCache(filepath.Join(parent, "default"))
	alternate := makeCache(filepath.Join(parent, "alternate"))
	t.Setenv("GOCACHE", primary)
	alias := filepath.Join(parent, "alias")
	if err := os.Symlink(alternate, alias); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"", "alternate", alternate + "/.", primary, parent, alias} {
		if _, err := OpenAlternateStore(invalid); err == nil {
			t.Errorf("accepted non-exact or non-alternate path %q", invalid)
		}
	}
	if store, err := OpenAlternateStore(alternate); err != nil || store.Root != alternate {
		t.Fatalf("exact alternate root = %+v, %v", store, err)
	}
	if err := os.Symlink(parent, filepath.Join(alternate, StateDirName)); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenAlternateStore(alternate); err == nil {
		t.Fatal("accepted a protocol state directory that is a symlink")
	}
}
