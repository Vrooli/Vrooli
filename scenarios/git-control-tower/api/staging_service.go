package main

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"git-control-tower/internal/gitpaths"
)

// StagingDeps contains dependencies for staging operations
type StagingDeps struct {
	Git     GitRunner
	RepoDir string
}

func resolveStagingPaths(deps StagingDeps, paths []string, scope string) (string, []string, error) {
	repoDir, err := validateGitRepoDeps(deps.Git, deps.RepoDir)
	if err != nil {
		return "", nil, err
	}

	if scope != "" && len(paths) == 0 {
		paths = expandScope(repoDir, scope)
	}

	return repoDir, paths, nil
}

// StageFiles stages the specified files
func StageFiles(ctx context.Context, deps StagingDeps, req StageRequest) (*StageResponse, error) {
	if err := requireHumanMutation(ctx, "stage files"); err != nil {
		return nil, err
	}
	repoDir, paths, err := resolveStagingPaths(deps, req.Paths, req.Scope)
	if err != nil {
		return nil, err
	}

	if len(paths) == 0 {
		return &StageResponse{Success: true, Staged: []string{}, Timestamp: time.Now().UTC()}, nil
	}

	if err := gitpaths.ValidateRepositoryRelativePaths(paths); err != nil {
		return &StageResponse{Success: false, Failed: paths, Errors: []string{err.Error()}, Timestamp: time.Now().UTC()}, nil
	}

	warnings, stageErr := deps.Git.Stage(ctx, repoDir, paths)
	if stageErr != nil {
		return &StageResponse{Success: false, Failed: paths, Errors: []string{stageErr.Error()}, Warnings: warnings, Timestamp: time.Now().UTC()}, nil
	}

	return &StageResponse{Success: true, Staged: paths, Warnings: warnings, Timestamp: time.Now().UTC()}, nil
}

// UnstageFiles unstages the specified files
func UnstageFiles(ctx context.Context, deps StagingDeps, req UnstageRequest) (*UnstageResponse, error) {
	if err := requireHumanMutation(ctx, "unstage files"); err != nil {
		return nil, err
	}
	repoDir, paths, err := resolveStagingPaths(deps, req.Paths, req.Scope)
	if err != nil {
		return nil, err
	}

	if len(paths) == 0 {
		return &UnstageResponse{Success: true, Unstaged: []string{}, Timestamp: time.Now().UTC()}, nil
	}

	if err := gitpaths.ValidateRepositoryRelativePaths(paths); err != nil {
		return &UnstageResponse{Success: false, Failed: paths, Errors: []string{err.Error()}, Timestamp: time.Now().UTC()}, nil
	}

	unstageErr := deps.Git.Unstage(ctx, repoDir, paths)
	if unstageErr != nil {
		return &UnstageResponse{Success: false, Failed: paths, Errors: []string{unstageErr.Error()}, Timestamp: time.Now().UTC()}, nil
	}

	return &UnstageResponse{Success: true, Unstaged: paths, Timestamp: time.Now().UTC()}, nil
}

// expandScope converts a scope (scenario:name, resource:name) to a repo-relative path prefix.
func expandScope(repoDir, scope string) []string {
	parts := strings.SplitN(scope, ":", 2)
	if len(parts) != 2 {
		return nil
	}

	scopeType := parts[0]
	scopeName := parts[1]
	if strings.TrimSpace(scopeName) == "" {
		return nil
	}

	path, err := resolveScopePath(repoDir, scopeType, scopeName)
	if err != nil {
		return nil
	}
	return []string{path}
}

// cleanFilePath sanitizes a file path for git operations
func cleanFilePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	// Clean the path to remove any .. traversals
	cleaned := filepath.Clean(path)
	// Remove leading slashes for relative paths
	cleaned = strings.TrimPrefix(cleaned, "/")
	return cleaned
}
