package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSharedIndexEditHoldsGitLockThroughPublication(t *testing.T) {
	repo := t.TempDir()
	indexPath := filepath.Join(repo, ".git", "index")
	if err := os.Mkdir(filepath.Dir(indexPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(indexPath, []byte("head and staged tail"), 0o640); err != nil {
		t.Fatal(err)
	}
	lockPath := indexPath + ".lock"
	err := editSharedIndex(t.Context(), indexPath, func(scratch string) error {
		old := time.Now().Add(-time.Minute)
		if err := os.Chtimes(lockPath, old, old); err != nil {
			return err
		}
		if cleanStaleLock(repo) {
			t.Fatal("stale recovery removed an active reconciliation lock")
		}
		other, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_ = other.Close()
			t.Fatal("competing Git writer acquired the index lock")
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		original, err := os.ReadFile(scratch)
		if err != nil || string(original) != "head and staged tail" {
			t.Fatalf("scratch index = %q, %v", original, err)
		}
		return os.WriteFile(scratch, []byte("reconciled head and staged tail"), 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	installed, err := os.ReadFile(indexPath)
	if err != nil || string(installed) != "reconciled head and staged tail" {
		t.Fatalf("published index = %q, %v", installed, err)
	}
	if _, err := os.Stat(lockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("publication left a lock: %v", err)
	}
}

func TestSharedIndexEditPreservesOriginalOnConflictAndCancellation(t *testing.T) {
	for _, test := range []string{"preexisting lock", "failed edit", "cancelled edit"} {
		t.Run(test, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			indexPath := filepath.Join(t.TempDir(), "index")
			lockPath := indexPath + ".lock"
			if err := os.WriteFile(indexPath, []byte("original"), 0o600); err != nil {
				t.Fatal(err)
			}
			if test == "preexisting lock" {
				if err := os.WriteFile(lockPath, []byte("other writer"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := editSharedIndex(ctx, indexPath, func(scratch string) error {
				switch test {
				case "preexisting lock":
					t.Fatal("edited behind another writer's lock")
				case "failed edit":
					return errors.New("index comparison failed")
				case "cancelled edit":
					cancel()
				}
				return os.WriteFile(scratch, []byte("replacement"), 0o600)
			})
			if err == nil {
				t.Fatal("edit unexpectedly published")
			}
			contents, err := os.ReadFile(indexPath)
			if err != nil || string(contents) != "original" {
				t.Fatalf("original index = %q, %v", contents, err)
			}
			lock, err := os.ReadFile(lockPath)
			if test == "preexisting lock" {
				if err != nil || string(lock) != "other writer" {
					t.Fatalf("other writer's lock = %q, %v", lock, err)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("failed edit left a lock: %v", err)
			}
		})
	}
}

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

func TestCandidateSelectionRetainsCachedStatsAndResetsPrivateCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX shell")
	}
	dir := t.TempDir()
	index := filepath.Join(dir, "index")
	if err := os.WriteFile(index, []byte("cached stats and unrelated staging"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FIXTURE_INDEX", index)
	script := filepath.Join(dir, "fixture-git")
	const fixture = `#!/bin/sh
set -eu
case "$*" in
  *"rev-parse --path-format=absolute --git-path index") echo "$FIXTURE_INDEX" ;;
  *"rev-parse --show-object-format") echo sha1 ;;
  *"read-tree --reset base")
    test "$GIT_INDEX_FILE" != "$FIXTURE_INDEX"
    cmp "$FIXTURE_INDEX" "$GIT_INDEX_FILE"
    printf base > "$GIT_INDEX_FILE" ;;
  *"ls-files --stage -z -- removed") ;;
  *"update-index -z --index-info")
    test "$(cat "$GIT_INDEX_FILE")" = base
    cat > "$GIT_INDEX_FILE" ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(script, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	runner := &ExecGitRunner{GitPath: script}
	candidate, err := runner.CaptureCandidateIndexPaths(t.Context(), dir, []string{"removed"}, "base")
	if err != nil {
		t.Fatal(err)
	}
	defer candidate.Close()
	got, err := os.ReadFile(candidate.Path)
	if err != nil || string(got) != "0 0000000000000000000000000000000000000000\tremoved\x00" {
		t.Fatalf("unexpected private update %q, error %v", got, err)
	}
}

func TestStagedPathsIncludeRenameSourceAndPreserveWhitespace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX shell")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "fixture-git")
	const fixture = `#!/bin/sh
case "$*" in
  *"diff --cached --name-only --no-renames -z --") printf ' old\000new\nfile\000' ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(script, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	runner := &ExecGitRunner{GitPath: script}
	got, err := runner.ListStagedFiles(t.Context(), dir)
	if err != nil || len(got) != 2 || got[0] != " old" || got[1] != "new\nfile" {
		t.Fatalf("staged paths = %q, error %v", got, err)
	}
}
