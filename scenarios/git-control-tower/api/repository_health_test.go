package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"git-control-tower/internal/buildidentity"
	testdb "github.com/vrooli/api-core/databasetest"
)

func TestCheckWorktreeMetadataUsesFilesystemOnly(t *testing.T) {
	t.Run("repository marker", func(t *testing.T) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := checkWorktreeMetadata(root); err != nil {
			t.Fatalf("check metadata: %v", err)
		}
	})

	t.Run("nested path is not mistaken for repository root", func(t *testing.T) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
		nested := filepath.Join(root, "packages", "example")
		if err := os.MkdirAll(nested, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := checkWorktreeMetadata(nested); err == nil {
			t.Fatal("expected nested path without its own repository marker to fail")
		}
	})

	t.Run("linked worktree pointer", func(t *testing.T) {
		root := t.TempDir()
		gitDir := filepath.Join(t.TempDir(), "worktrees", "linked")
		if err := os.MkdirAll(gitDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: "+gitDir+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := checkWorktreeMetadata(root); err != nil {
			t.Fatalf("check linked-worktree metadata: %v", err)
		}
	})

	t.Run("missing metadata", func(t *testing.T) {
		if err := checkWorktreeMetadata(t.TempDir()); err == nil {
			t.Fatal("expected missing metadata error")
		}
	})

	t.Run("dangling linked worktree pointer", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: ./missing\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := checkWorktreeMetadata(root); err == nil {
			t.Fatal("expected missing linked-worktree target error")
		}
	})
}

func TestRepositoryHealthDoesNotStartGit(t *testing.T) {
	t.Setenv("VROOLI_BUILD_IDENTITY", "sha256:lifecycle-source")
	previousArtifactIdentity := buildidentity.SourceIdentity
	buildidentity.SourceIdentity = "sha256:embedded-artifact"
	t.Cleanup(func() { buildidentity.SourceIdentity = previousArtifactIdentity })

	store := newTestRepoStore(t)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Upsert(context.Background(), RepoRecord{Path: root, Name: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetActive(context.Background(), repo.ID); err != nil {
		t.Fatal(err)
	}

	git := NewFakeGitRunner()
	git.GitAvailable = true
	server := &Server{git: git, repos: NewRepoService(store, git)}
	recorder := httptest.NewRecorder()
	server.repositoryHealthHandler(testdb.OpenSQLiteMemory(t)).ServeHTTP(recorder, httptest.NewRequest("GET", "/health", nil))

	var result struct {
		HealthCheckResult
		BuildIdentity         string `json:"build_identity"`
		ArtifactBuildIdentity string `json:"artifact_build_identity"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode health response: %v", err)
	}
	if recorder.Code != 200 || !result.Readiness {
		t.Fatalf("health response = %d, %+v", recorder.Code, result)
	}
	if result.BuildIdentity != "sha256:lifecycle-source" || result.ArtifactBuildIdentity != "sha256:embedded-artifact" {
		t.Fatalf("health identities = lifecycle %q, artifact %q", result.BuildIdentity, result.ArtifactBuildIdentity)
	}
	if git.AssertCalled("RevParse") || git.AssertCalled("ResolveRepoRoot") {
		t.Fatalf("health probe invoked Git: calls=%+v", git.Calls)
	}
}
