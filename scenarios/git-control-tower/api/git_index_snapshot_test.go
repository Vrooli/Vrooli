package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotCandidateIndexIsPrivateAndPreservesSourceBytes(t *testing.T) {
	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "index")
	sourceBytes := []byte("index bytes with arbitrary extensions\x00\xff")
	if err := os.WriteFile(sourcePath, sourceBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	candidate, err := snapshotCandidateIndexFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if candidate.Path == sourcePath || filepath.Dir(candidate.Path) != dir {
		t.Fatalf("candidate path = %q, source = %q", candidate.Path, sourcePath)
	}
	candidateBytes, err := os.ReadFile(candidate.Path)
	if err != nil || !bytes.Equal(candidateBytes, sourceBytes) {
		t.Fatalf("candidate bytes = %v, err = %v", candidateBytes, err)
	}
	if err := os.WriteFile(candidate.Path, []byte("private mutation"), 0o600); err != nil {
		t.Fatal(err)
	}
	stillSource, err := os.ReadFile(sourcePath)
	if err != nil || !bytes.Equal(stillSource, sourceBytes) {
		t.Fatalf("shared index changed: bytes = %v, err = %v", stillSource, err)
	}
	if err := os.WriteFile(candidate.Path+".lock", []byte("private lock"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := candidate.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{candidate.Path, candidate.Path + ".lock"} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("private candidate artifact %q remains: %v", path, err)
		}
	}
	if _, err := os.Stat(sourcePath); err != nil {
		t.Fatalf("cleanup removed shared index: %v", err)
	}
}

func TestEnvironmentWithCandidateIndexReplacesInheritedIndex(t *testing.T) {
	ctx := context.WithValue(context.Background(), proposalEnvironmentKey{}, []string{
		"PATH=/tools",
		"GIT_INDEX_FILE=/shared/index",
		"GIT_DIR=/candidate/.git",
	})
	env := environmentWithGitIndex(ctx, "/private/candidate-index")
	count := 0
	for _, value := range env {
		if len(value) >= len("GIT_INDEX_FILE=") && value[:len("GIT_INDEX_FILE=")] == "GIT_INDEX_FILE=" {
			count++
			if value != "GIT_INDEX_FILE=/private/candidate-index" {
				t.Fatalf("candidate index environment = %q", value)
			}
		}
	}
	if count != 1 {
		t.Fatalf("GIT_INDEX_FILE entries = %d, want 1", count)
	}
}

func TestIndexInfoUpdatesRetainOnlySelectedStageZeroEntries(t *testing.T) {
	paths := []string{"line\nbreak.go", "new.go", "space name.go"}
	output := []byte("100644 " + string(bytes.Repeat([]byte{'a'}, 40)) + " 0\tline\nbreak.go\x00" +
		"100755 " + string(bytes.Repeat([]byte{'b'}, 40)) + " 0\tspace name.go\x00")
	got, err := indexInfoUpdates(output, paths, 40)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte("100644 " + string(bytes.Repeat([]byte{'a'}, 40)) + "\tline\nbreak.go\x00" +
		"0 " + string(bytes.Repeat([]byte{'0'}, 40)) + "\tnew.go\x00" +
		"100755 " + string(bytes.Repeat([]byte{'b'}, 40)) + "\tspace name.go\x00")
	if !bytes.Equal(got, want) {
		t.Fatalf("index-info updates = %q, want %q", got, want)
	}
}

func TestIndexInfoUpdatesRejectUnmergedAndUnselectedEntries(t *testing.T) {
	zero := string(bytes.Repeat([]byte{'a'}, 40))
	for _, test := range []struct {
		name   string
		output []byte
		paths  []string
	}{
		{name: "unmerged", output: []byte("100644 " + zero + " 2\ta.go\x00"), paths: []string{"a.go"}},
		{name: "unselected", output: []byte("100644 " + zero + " 0\tb.go\x00"), paths: []string{"a.go"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := indexInfoUpdates(test.output, test.paths, 40); err == nil {
				t.Fatal("expected invalid candidate index entry to be rejected")
			}
		})
	}
}

func TestCandidateIndexReconciliationPreservesTailAndRejectsDrift(t *testing.T) {
	paths := []string{"head.go", "removed.go"}
	expected := []byte("100644 " + string(bytes.Repeat([]byte{'a'}, 40)) + " 0\thead.go\x00")
	committed := []byte("100644 " + string(bytes.Repeat([]byte{'b'}, 40)) + " 0\thead.go\x00")
	updates, err := candidateIndexReconciliationUpdates(expected, expected, committed, paths, 40)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte("100644 " + string(bytes.Repeat([]byte{'b'}, 40)) + "\thead.go\x00" +
		"0 " + string(bytes.Repeat([]byte{'0'}, 40)) + "\tremoved.go\x00")
	if !bytes.Equal(updates, want) {
		t.Fatalf("reconciliation updates = %q, want %q", updates, want)
	}
	if _, err := candidateIndexReconciliationUpdates(expected, []byte("tail changed the head entry"), committed, paths, 40); err == nil {
		t.Fatal("changed committed path was allowed to overwrite newer shared-index content")
	}
}
