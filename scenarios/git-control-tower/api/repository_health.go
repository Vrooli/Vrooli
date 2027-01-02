package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// checkWorktreeMetadata verifies the configured repository path using filesystem
// metadata only. Readiness probes must not start Git; besides avoiding a process
// on every health poll, this keeps lifecycle validation free of repository
// commands. Repository records are normalized to the worktree root at open
// time, so the marker must belong to this exact directory rather than an
// unrelated ancestor.
func checkWorktreeMetadata(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("configured repository path is empty")
	}

	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("resolve configured repository path: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("inspect configured repository path: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("configured repository path is not a directory")
	}

	marker := filepath.Join(root, ".git")
	info, err = os.Stat(marker)
	if err != nil {
		return fmt.Errorf("inspect repository metadata marker: %w", err)
	}
	if info.IsDir() {
		return nil
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("repository metadata marker is not a directory or regular file")
	}
	return checkGitdirPointer(marker)
}

func checkGitdirPointer(marker string) error {
	contents, err := os.ReadFile(marker)
	if err != nil {
		return fmt.Errorf("read linked-worktree metadata pointer: %w", err)
	}
	line := strings.TrimSpace(string(contents))
	gitDir, ok := strings.CutPrefix(line, "gitdir:")
	if !ok || strings.TrimSpace(gitDir) == "" {
		return fmt.Errorf("linked-worktree metadata pointer is invalid")
	}
	gitDir = strings.TrimSpace(gitDir)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(filepath.Dir(marker), gitDir)
	}
	info, err := os.Stat(gitDir)
	if err != nil {
		return fmt.Errorf("inspect linked-worktree metadata: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("linked-worktree metadata target is not a directory")
	}
	return nil
}
