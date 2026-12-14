package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"
)

// [REQ:GCT-OT-P0-004] Stage/unstage operations

// --- Unit Tests using FakeGitRunner (fast, safe, no real git) ---

func TestStageFiles_RequiresGitRunner(t *testing.T) {
	ctx := authorizedHumanContext()
	_, err := StageFiles(ctx, StagingDeps{
		Git:     nil,
		RepoDir: "/tmp",
	}, StageRequest{Paths: []string{"file.txt"}})
	if err == nil || !strings.Contains(err.Error(), "git runner is required") {
		t.Fatalf("expected 'git runner is required' error, got %v", err)
	}
}

func TestStageFiles_RequiresRepoDir(t *testing.T) {
	ctx := authorizedHumanContext()
	fakeGit := NewFakeGitRunner()
	_, err := StageFiles(ctx, StagingDeps{
		Git:     fakeGit,
		RepoDir: "",
	}, StageRequest{Paths: []string{"file.txt"}})
	if err == nil || !strings.Contains(err.Error(), "repo dir is required") {
		t.Fatalf("expected 'repo dir is required' error, got %v", err)
	}
}

func TestStageFiles_EmptyPaths(t *testing.T) {
	ctx := authorizedHumanContext()
	fakeGit := NewFakeGitRunner()
	result, err := StageFiles(ctx, StagingDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, StageRequest{Paths: []string{}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected success for empty paths")
	}
	if len(result.Staged) != 0 {
		t.Fatalf("expected no staged files")
	}
	// Ensure git was NOT called for empty paths
	if fakeGit.AssertCalled("Stage") {
		t.Fatalf("git stage should not be called for empty paths")
	}
}

func TestStageFiles_WithFakeGit(t *testing.T) {
	fakeGit := NewFakeGitRunner().
		AddUntrackedFile("newfile.txt").
		AddUnstagedFile("modified.txt")

	result, err := StageFiles(authorizedHumanContext(), StagingDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, StageRequest{
		Paths: []string{"newfile.txt", "modified.txt"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected success, got errors: %v", result.Errors)
	}
	if len(result.Staged) != 2 {
		t.Fatalf("expected 2 staged files, got %d", len(result.Staged))
	}
	if !fakeGit.AssertCalled("Stage") {
		t.Fatalf("expected Stage to be called")
	}
}

func TestStageFiles_PathTraversalBlocked(t *testing.T) {
	fakeGit := NewFakeGitRunner()

	result, err := StageFiles(authorizedHumanContext(), StagingDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, StageRequest{
		Paths: []string{"reviewed.go", "nested/../different.go"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success || fakeGit.AssertCalled("Stage") {
		t.Fatalf("noncanonical selection must fail as a unit, got staged: %v", result.Staged)
	}
}

func TestStageFiles_PreservesExactRepositoryPaths(t *testing.T) {
	path := "notes[1] .txt "
	fakeGit := NewFakeGitRunner().AddUntrackedFile(path)
	result, err := StageFiles(authorizedHumanContext(), StagingDeps{Git: fakeGit, RepoDir: "/fake/repo"}, StageRequest{Paths: []string{path}})
	if err != nil || !result.Success || len(result.Staged) != 1 || result.Staged[0] != path || !fakeGit.AssertCalledWith("Stage", path) {
		t.Fatalf("literal staging did not preserve %q: %+v, %v", path, result, err)
	}
}

func TestStageFiles_GitError(t *testing.T) {
	fakeGit := NewFakeGitRunner()
	fakeGit.StageError = fmt.Errorf("simulated git add failure")

	result, err := StageFiles(authorizedHumanContext(), StagingDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, StageRequest{
		Paths: []string{"file.txt"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Fatalf("expected failure due to git error")
	}
	if len(result.Errors) == 0 {
		t.Fatalf("expected errors to be populated")
	}
}

func TestUnstageFiles_RequiresGitRunner(t *testing.T) {
	ctx := authorizedHumanContext()
	_, err := UnstageFiles(ctx, StagingDeps{
		Git:     nil,
		RepoDir: "/tmp",
	}, UnstageRequest{Paths: []string{"file.txt"}})
	if err == nil || !strings.Contains(err.Error(), "git runner is required") {
		t.Fatalf("expected 'git runner is required' error, got %v", err)
	}
}

func TestUnstageFiles_RequiresRepoDir(t *testing.T) {
	ctx := authorizedHumanContext()
	fakeGit := NewFakeGitRunner()
	_, err := UnstageFiles(ctx, StagingDeps{
		Git:     fakeGit,
		RepoDir: "",
	}, UnstageRequest{Paths: []string{"file.txt"}})
	if err == nil || !strings.Contains(err.Error(), "repo dir is required") {
		t.Fatalf("expected 'repo dir is required' error, got %v", err)
	}
}

func TestUnstageFiles_WithFakeGit(t *testing.T) {
	fakeGit := NewFakeGitRunner().
		AddStagedFile("staged.txt")

	result, err := UnstageFiles(authorizedHumanContext(), StagingDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, UnstageRequest{
		Paths: []string{"staged.txt"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected success, got errors: %v", result.Errors)
	}
	if len(result.Unstaged) != 1 {
		t.Fatalf("expected 1 unstaged file, got %d", len(result.Unstaged))
	}
	if !fakeGit.AssertCalled("Unstage") {
		t.Fatalf("expected Unstage to be called")
	}
}

func TestUnstageFiles_GitError(t *testing.T) {
	fakeGit := NewFakeGitRunner()
	fakeGit.UnstageError = fmt.Errorf("simulated git reset failure")

	result, err := UnstageFiles(authorizedHumanContext(), StagingDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, UnstageRequest{
		Paths: []string{"file.txt"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Fatalf("expected failure due to git error")
	}
	if len(result.Errors) == 0 {
		t.Fatalf("expected errors to be populated")
	}
}

func TestStageFiles_WithFakeRunner(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddUntrackedFile("test.txt")
	result, err := StageFiles(authorizedHumanContext(), StagingDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, StageRequest{
		Paths: []string{"test.txt"},
	})
	if err != nil {
		t.Fatalf("StageFiles failed: %v", err)
	}

	if !result.Success {
		t.Fatalf("expected success, got errors: %v", result.Errors)
	}
	if len(result.Staged) != 1 {
		t.Fatalf("expected 1 staged file, got %d", len(result.Staged))
	}
	if result.Staged[0] != "test.txt" {
		t.Fatalf("expected staged file 'test.txt', got %q", result.Staged[0])
	}

	if !fakeGit.AssertCalled("Stage") {
		t.Fatalf("expected Stage to be called")
	}
}

func TestUnstageFiles_WithFakeRunner(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("test.txt")
	result, err := UnstageFiles(authorizedHumanContext(), StagingDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, UnstageRequest{
		Paths: []string{"test.txt"},
	})
	if err != nil {
		t.Fatalf("UnstageFiles failed: %v", err)
	}

	if !result.Success {
		t.Fatalf("expected success, got errors: %v", result.Errors)
	}
	if len(result.Unstaged) != 1 {
		t.Fatalf("expected 1 unstaged file, got %d", len(result.Unstaged))
	}

	if !fakeGit.AssertCalled("Unstage") {
		t.Fatalf("expected Unstage to be called")
	}
}

func TestExpandScope(t *testing.T) {
	repoDir := t.TempDir()
	repocontracttest.WriteRepoContract(t, repoDir, "scenarios")

	tests := []struct {
		scope    string
		expected []string
	}{
		{"scenario:foo", []string{"scenarios/foo/"}},
		{"resource:bar", []string{"resources/bar/"}},
		{"package:baz", []string{"packages/baz/"}},
		{"invalid", nil},
		{"", nil},
	}

	for _, tc := range tests {
		result := expandScope(repoDir, tc.scope)
		if len(result) != len(tc.expected) {
			t.Errorf("expandScope(%q) = %v, want %v", tc.scope, result, tc.expected)
			continue
		}
		for i := range result {
			if result[i] != tc.expected[i] {
				t.Errorf("expandScope(%q)[%d] = %q, want %q", tc.scope, i, result[i], tc.expected[i])
			}
		}
	}
}

func TestCleanFilePath(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"file.txt", "file.txt"},
		{"/file.txt", "file.txt"},
		{"./file.txt", "file.txt"},
		{"../file.txt", "../file.txt"},
		{"  file.txt  ", "file.txt"},
		{"", ""},
		{"dir/file.txt", "dir/file.txt"},
		{"/dir/file.txt", "dir/file.txt"},
	}

	for _, tc := range tests {
		result := cleanFilePath(tc.input)
		if result != tc.expected {
			t.Errorf("cleanFilePath(%q) = %q, want %q", tc.input, result, tc.expected)
		}
	}
}
