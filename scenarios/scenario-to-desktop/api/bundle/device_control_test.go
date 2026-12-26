package bundle

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

func TestStaticUIStagesCurrentChunks(t *testing.T) {
	m := &manifest.Manifest{Services: []manifest.Service{{
		ID: "ui", Type: "ui-bundle", DistRoot: "ui/dist", AssetDirs: []string{"ui/dist"},
		Binaries: map[string]manifest.Binary{"linux-x64": {Path: "ui/dist/index.html"}},
	}}}
	src, out := t.TempDir(), t.TempDir()
	chunks := []string{"ui/dist/index.html", "ui/dist/assets/current-hash.js", "ui/dist/assets/current-hash.css"}
	for _, chunk := range chunks {
		target := filepath.Join(src, chunk)
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(chunk), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := NewPackager().stageAllServices(m, []string{"linux-amd64"}, src, out, t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	for _, chunk := range chunks {
		data, err := os.ReadFile(filepath.Join(out, chunk))
		if err != nil || string(data) != chunk {
			t.Fatalf("missing %s: %v", chunk, err)
		}
	}
}

func TestStaticUIPinsExactPublishedTree(t *testing.T) {
	root, staged := t.TempDir(), t.TempDir()
	folder := filepath.Join(root, "ui", "dist")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(folder, "index.html")
	if err := os.WriteFile(entry, []byte("fresh"), 0600); err != nil {
		t.Fatal(err)
	}
	service := manifest.Service{ID: "ui", Type: "ui-bundle", DistRoot: "ui/dist",
		Assets:   []manifest.Asset{{Path: "ui/dist/index.html", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("fresh"))), SizeBytes: 5}},
		Binaries: map[string]manifest.Binary{"linux-x64": {Path: "ui/dist/index.html"}},
	}
	stage := func() error { _, err := NewPackager().stageUIService(service, root, staged, t.TempDir()); return err }
	if err := stage(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := stage(); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("changed bytes accepted: %v", err)
	}
	if err := os.WriteFile(entry, []byte("fresh"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staged, "ui", "dist", "old.js"), []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := stage(); err == nil || !strings.Contains(err.Error(), "unexpected file") {
		t.Fatalf("stale chunk accepted: %v", err)
	}
}
