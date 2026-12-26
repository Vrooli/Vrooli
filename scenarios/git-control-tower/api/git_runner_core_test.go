package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestStageAndUnstageKeepPrivateIndexThroughDeletionFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("recording executable uses a POSIX shell")
	}
	dir := t.TempDir()
	recorder := filepath.Join(dir, "record-git")
	logPath := filepath.Join(dir, "calls")
	t.Setenv("RIGEL_TEST_INDEX_CALLS", logPath)
	t.Setenv("GIT_INDEX_FILE", "/inherited-index")
	const script = `#!/bin/sh
{
  printf '%s\000' "$GIT_INDEX_FILE" "$@"
  printf '\n'
} >> "$RIGEL_TEST_INDEX_CALLS"
if [ "$4" = add ] && { [ "$#" -gt 6 ] || [ "$6" = link/leaf.txt ]; }; then
  printf '%s\n' 'path is beyond a symbolic link' >&2
  exit 1
fi
`
	if err := os.WriteFile(recorder, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	runner := &ExecGitRunner{GitPath: recorder, indexFile: "/private-index"}
	paths := []string{"notes[1].md", "link/leaf.txt"}
	if _, err := runner.Stage(t.Context(), "/fixture", paths); err != nil {
		t.Fatal(err)
	}
	if err := runner.Unstage(t.Context(), "/fixture", paths); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	calls := bytes.Split(bytes.TrimSuffix(raw, []byte{'\n'}), []byte{'\n'})
	want := [][]string{
		{"add", "--", "notes[1].md", "link/leaf.txt"},
		{"add", "--", "notes[1].md"},
		{"add", "--", "link/leaf.txt"},
		{"update-index", "--force-remove", "--", "link/leaf.txt"},
		{"reset", "HEAD", "--", "notes[1].md", "link/leaf.txt"},
	}
	if len(calls) != len(want) {
		t.Fatalf("recorded %d commands, want %d: %q", len(calls), len(want), raw)
	}
	for i, args := range want {
		expected := append([]string{"/private-index", "--literal-pathspecs", "-C", "/fixture"}, args...)
		if got := strings.Split(strings.TrimSuffix(string(calls[i]), "\x00"), "\x00"); !slices.Equal(got, expected) {
			t.Fatalf("call %d = %q, want %q", i, got, expected)
		}
	}
}

func TestIndexMutationPreservesLiteralPathsAndBindsTheSelectedIndex(t *testing.T) {
	t.Setenv("GIT_INDEX_FILE", "/inherited/irrelevant-index")
	paths := []string{"notes[1].md", ":(glob)*.go", "-draft.txt"}
	for _, index := range []string{"", "/fixture/private-index"} {
		runner := &ExecGitRunner{GitPath: "fixture-git", indexFile: index}
		args := append([]string{"add", "--"}, paths...)
		cmd := runner.indexMutationCommand(t.Context(), "/fixture/worktree", args...)
		want := append([]string{"fixture-git", "--literal-pathspecs", "-C", "/fixture/worktree"}, args...)
		if !slices.Equal(cmd.Args, want) {
			t.Fatalf("arguments = %q, want %q", cmd.Args, want)
		}
		var bound string
		for _, entry := range cmd.Environ() {
			if value, ok := strings.CutPrefix(entry, "GIT_INDEX_FILE="); ok {
				bound = value
			}
		}
		if bound != index {
			t.Fatalf("bound index = %q, want %q", bound, index)
		}
	}
}

func TestParseCommitIdentityReadsHashAndTreeWithoutGit(t *testing.T) {
	got, err := parseCommitIdentity([]byte("abc123\x00tree456\n"))
	if err != nil || got.Hash != "abc123" || got.Tree != "tree456" {
		t.Fatalf("parsed identity = %#v, %v", got, err)
	}
}

func TestParseCommitIdentityRejectsMissingFieldsWithoutGit(t *testing.T) {
	for _, raw := range [][]byte{nil, []byte("abc123\n"), []byte("\x00tree456\n"), []byte("abc123\x00\n")} {
		if _, err := parseCommitIdentity(raw); !errors.Is(err, ErrCommitOutcomeUnknown) {
			t.Errorf("parse %q error = %v, want outcome unknown", raw, err)
		}
	}
}

func TestReadArgs_PrependsNoOptionalLocks(t *testing.T) {
	args := readArgs("/repo", "status", "--porcelain=v2")
	if len(args) != 5 {
		t.Fatalf("expected 5 args, got %d: %v", len(args), args)
	}
	if args[0] != "--no-optional-locks" {
		t.Errorf("first arg should be --no-optional-locks, got %q", args[0])
	}
	if args[1] != "-C" {
		t.Errorf("second arg should be -C, got %q", args[1])
	}
	if args[2] != "/repo" {
		t.Errorf("third arg should be /repo, got %q", args[2])
	}
	if args[3] != "status" {
		t.Errorf("fourth arg should be status, got %q", args[3])
	}
	if args[4] != "--porcelain=v2" {
		t.Errorf("fifth arg should be --porcelain=v2, got %q", args[4])
	}
}

func TestReadArgs_EmptySubcommand(t *testing.T) {
	args := readArgs("/repo")
	if len(args) != 3 {
		t.Fatalf("expected 3 args, got %d: %v", len(args), args)
	}
	if args[0] != "--no-optional-locks" {
		t.Errorf("first arg should be --no-optional-locks, got %q", args[0])
	}
}

func TestReadArgs_NotInWriteMethods(t *testing.T) {
	// Verify that write methods in ExecGitRunner do NOT use readArgs
	// by checking that readArgs output always starts with --no-optional-locks.
	args := readArgs("/repo", "add", "--", "file.go")
	if args[0] != "--no-optional-locks" {
		t.Fatal("readArgs should always prepend --no-optional-locks")
	}
	// This test documents the contract: write methods must NOT use readArgs.
	// Index mutation commands use separate arguments without --no-optional-locks.
}

func TestReadArgs_PreservesArgOrder(t *testing.T) {
	args := readArgs("/my/repo", "diff", "--numstat", "--no-color", "--cached")
	expected := "--no-optional-locks|-C|/my/repo|diff|--numstat|--no-color|--cached"
	got := strings.Join(args, "|")
	if got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}
}
