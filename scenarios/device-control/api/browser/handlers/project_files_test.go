package handlers

import (
	"testing"
)

func TestSafeJoinProjectPath(t *testing.T) {
	root := "/tmp/project"
	if abs, err := safeJoinProjectPath(root, "workflows/a.json"); err != nil || abs != "/tmp/project/workflows/a.json" {
		t.Fatalf("happy path failed: %q err=%v", abs, err)
	}
	if _, err := safeJoinProjectPath("", "x.json"); err == nil {
		t.Fatalf("empty root must error")
	}
	if _, err := safeJoinProjectPath(root, "../escape"); err == nil {
		t.Fatalf("traversal must error")
	}
}
