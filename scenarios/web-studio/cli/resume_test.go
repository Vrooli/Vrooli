package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestResumeUnmanagedPresentation(t *testing.T) {
	t.Log("[REQ:WS-P1-007]")
	base := t.TempDir()
	root := filepath.Join(base, "works")
	writeFile(t, filepath.Join(root, ".keep"), "")
	writeFile(t, filepath.Join(base, "versions", "demo--main", "slides", "index.html"), "original")
	var w resumeWork
	if err := json.Unmarshal([]byte(`{"id":"demo","primaryLabel":"main","versions":[{"id":"demo--v9","label":"v9"},{"id":"demo--main","label":"main","entry":"slides/index.html"}]}`), &w); err != nil {
		t.Fatal(err)
	}
	id, label, err := resumeFolder(root, w)
	if err != nil || id != "demo" || label != "main" {
		t.Fatal(id, label, err)
	}
	idx, err := loadWorksIndex(root)
	if err != nil {
		t.Fatal(err)
	}
	result, err := syncOne(root, id, idx, true)
	if err != nil || result["result"] != "unchanged" {
		t.Fatal(result, err)
	}
	path := filepath.Join(root, id, "slides", "index.html")
	writeFile(t, path, "unsaved")
	if _, _, err := resumeFolder(root, w); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "unsaved" {
		t.Fatal(string(data), err)
	}
}
