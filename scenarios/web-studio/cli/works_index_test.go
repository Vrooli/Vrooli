package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReconcileWorksIndexRemovesDeletedWork(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VROOLI_RUNTIME_HOME", home)
	root := filepath.Join(home, "data", "vrooli", "web-studio", "works")
	for _, d := range []string{"keep", "gone"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	idx := &worksIndex{Works: map[string]worksIndexEntry{
		"keep": {WorkID: "work-a", Label: "v1"},
		"gone": {WorkID: "work-b", Label: "v1"},
	}}
	if err := saveWorksIndex(root, idx); err != nil {
		t.Fatal(err)
	}

	notes := reconcileWorksIndex("work-b", true)
	if len(notes) != 1 {
		t.Fatalf("expected one note, got %v", notes)
	}
	if _, err := os.Stat(filepath.Join(root, "gone")); !os.IsNotExist(err) {
		t.Fatalf("source folder for deleted work should be removed, stat err=%v", err)
	}

	reloaded, err := loadWorksIndex(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reloaded.Works["gone"]; ok {
		t.Fatalf("index still references the deleted work")
	}
	if _, ok := reloaded.Works["keep"]; !ok {
		t.Fatalf("index lost the unrelated work")
	}
}

func TestSyncOneResyncsOnEntryChange(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VROOLI_RUNTIME_HOME", home)
	root := filepath.Join(home, "data", "vrooli", "web-studio", "works")
	dir := filepath.Join(root, "w1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>hi</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash, err := hashDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	idx := &worksIndex{Works: map[string]worksIndexEntry{"w1": {WorkID: "wk", Label: "v1", Hash: hash, Entry: "index.html"}}}
	row, err := syncOne(root, "w1", idx, true)
	if err != nil {
		t.Fatal(err)
	}
	if row["result"] != "unchanged" {
		t.Fatalf("same content + same entry should be unchanged, got %v", row["result"])
	}
	// Same bytes, different declared entry ⇒ a new presentation ⇒ re-sync.
	idx.Works["w1"] = worksIndexEntry{WorkID: "wk", Label: "v1", Hash: hash, Entry: "elsewhere.html"}
	row, err = syncOne(root, "w1", idx, true)
	if err != nil {
		t.Fatal(err)
	}
	if row["result"] != "would-sync" {
		t.Fatalf("entry change should re-sync, got %v", row["result"])
	}
}

func TestReconcileWorksIndexKeepSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VROOLI_RUNTIME_HOME", home)
	root := filepath.Join(home, "data", "vrooli", "web-studio", "works")
	if err := os.MkdirAll(filepath.Join(root, "gone"), 0o755); err != nil {
		t.Fatal(err)
	}
	idx := &worksIndex{Works: map[string]worksIndexEntry{"gone": {WorkID: "work-b", Label: "v1"}}}
	if err := saveWorksIndex(root, idx); err != nil {
		t.Fatal(err)
	}
	reconcileWorksIndex("work-b", false)
	if _, err := os.Stat(filepath.Join(root, "gone")); err != nil {
		t.Fatalf("folder should be kept with keepSource: %v", err)
	}
}
