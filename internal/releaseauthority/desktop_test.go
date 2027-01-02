package releaseauthority

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	component "github.com/vrooli/vrooli/packages/desktop-component"
)

func TestSignComponentRequiresTheReviewedDesktopProof(t *testing.T) {
	authority, root := newTestAuthority(t)
	if _, err := authority.Initialize(root, false); err != nil {
		t.Fatal(err)
	}
	stage, tree := t.TempDir(), t.TempDir()
	for name, content := range map[string]string{
		".vrooli/service.json": `{"service":{"name":"alpha"},"components":{"api":{}}}`,
		"api/alpha":            "fixture",
		"ui/index.html":        "fixture",
	} {
		path := filepath.Join(tree, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	e, err := component.PackApp(tree, filepath.Join(stage, ComponentArchiveFile), component.Entry{
		Version: "1.0.0", Publisher: component.VrooliPublisher, OS: "linux", Arch: "amd64", License: "MIT", ReleasedAt: "2026-12-24T00:00:00Z",
		ArtifactURL: "https://example.invalid/alpha", Desktop: &component.DesktopLaunch{SchemaVersion: 1, Binary: "api/alpha", UI: "ui", Health: "/health"},
	})
	if err != nil {
		t.Fatal(err)
	}
	put := func(name string, v any) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stage, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	reject := func() {
		if _, err := authority.SignComponent(root, stage, false); err == nil {
			t.Fatal("unreviewed proof accepted")
		}
		if _, err := os.Lstat(filepath.Join(stage, ComponentSignedFile)); !os.IsNotExist(err) {
			t.Fatal("signature issued")
		}
	}
	put(ComponentEntryFile, e)
	reject()
	check := component.StartCheck{SchemaVersion: 2, Started: true, CheckedAt: time.Now().UTC(), SHA256: e.SHA256, OS: e.OS, Arch: e.Arch, TreeSHA256: e.TreeSHA256, Isolation: "linux-bwrap-v1"}
	put(component.StartCheckFile, check)
	reject()
	e, err = e.WithStartProof(stage)
	if err != nil {
		t.Fatal(err)
	}
	put(ComponentEntryFile, e)
	bad := check
	bad.Started = false
	put(component.StartCheckFile, bad)
	reject()
	put(component.StartCheckFile, check)
	got, err := authority.SignComponent(root, stage, false)
	if err != nil || !got.Entry.HasDesktopProof() {
		t.Fatal(err)
	}
}
