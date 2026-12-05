package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/database"
)

func TestRepoService_OpenSetsActive(t *testing.T) {
	store := newTestRepoStore(t)
	git := NewFakeGitRunner()
	service := NewRepoService(store, git)

	repo, err := service.Open(authorizedHumanContext(), "/demo")
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	if repo == nil || repo.Path != "/demo" {
		t.Fatalf("unexpected repo: %#v", repo)
	}

	active, err := store.GetActive(context.Background())
	if err != nil {
		t.Fatalf("get active: %v", err)
	}
	if active == nil || active.ID != repo.ID {
		t.Fatalf("expected active repo id %d, got %#v", repo.ID, active)
	}
}

func TestRepoService_ResolveWithRepoID(t *testing.T) {
	store := newTestRepoStore(t)
	git := NewFakeGitRunner()
	service := NewRepoService(store, git)

	repo, err := service.Open(authorizedHumanContext(), "/demo")
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}

	req := httptest.NewRequest("GET", "/api/v1/repo/status", nil)
	req.Header.Set(repoIDHeader, fmt.Sprintf("%d", repo.ID))

	resolved, err := service.Resolve(context.Background(), req)
	if err != nil {
		t.Fatalf("resolve repo: %v", err)
	}
	if resolved.ID != repo.ID {
		t.Fatalf("expected repo id %d, got %d", repo.ID, resolved.ID)
	}
	if resolved.Path != repo.Path {
		t.Fatalf("expected repo path %q, got %q", repo.Path, resolved.Path)
	}
}

func TestRepoService_ResolveIDMatchesExplicitAndDefaultSelection(t *testing.T) {
	store := newTestRepoStore(t)
	git := NewFakeGitRunner()
	git.RepoRoot = "/fallback"
	service := NewRepoService(store, git)

	opened, err := service.Open(authorizedHumanContext(), "/demo")
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	explicit, err := service.ResolveID(context.Background(), opened.ID)
	if err != nil || explicit.ID != opened.ID || explicit.Path != opened.Path || explicit.Source != "explicit" {
		t.Fatalf("ResolveID explicit = %#v, %v", explicit, err)
	}
	active, err := service.ResolveID(context.Background(), 0)
	if err != nil || active.ID != opened.ID || active.Path != opened.Path || active.Source != "active" {
		t.Fatalf("ResolveID active = %#v, %v", active, err)
	}
}

func TestRepoService_ResolveFallbackDoesNotMutateRegistry(t *testing.T) {
	store := newTestRepoStore(t)
	git := NewFakeGitRunner()
	git.RepoRoot = "/fallback"
	service := NewRepoService(store, git)

	req := httptest.NewRequest("GET", "/api/v1/repo/status", nil)
	resolved, err := service.Resolve(context.Background(), req)
	if err != nil {
		t.Fatalf("resolve repo: %v", err)
	}
	if resolved.Path != "/fallback" {
		t.Fatalf("expected fallback path, got %q", resolved.Path)
	}

	active, err := store.GetActive(context.Background())
	if err != nil {
		t.Fatalf("get active: %v", err)
	}
	if active != nil {
		t.Fatalf("read-only fallback resolution mutated registry: %#v", active)
	}
}

func TestRepoService_SetActiveRequiresHumanAuthority(t *testing.T) {
	store := newTestRepoStore(t)
	git := NewFakeGitRunner()
	service := NewRepoService(store, git)
	if _, err := service.SetActive(context.Background(), 1); err == nil {
		t.Fatal("expected unauthenticated repository selection to be refused")
	}
}

func TestRepoService_CloneCallsGitClone(t *testing.T) {
	store := newTestRepoStore(t)
	git := NewFakeGitRunner()
	service := NewRepoService(store, git)

	repo, err := service.Clone(authorizedHumanContext(), "https://example.com/repo.git", "/clone")
	if err != nil {
		t.Fatalf("clone repo: %v", err)
	}
	if repo == nil || repo.Path != "/clone" {
		t.Fatalf("unexpected repo: %#v", repo)
	}

	found := false
	for _, call := range git.Calls {
		if call.Method == "Clone" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected git clone to be called")
	}
}

func TestTestModeRequiresAnActiveFixtureRepository(t *testing.T) {
	git := NewFakeGitRunner()
	git.RepoRoot = "/working-checkout"
	service := NewRepoService(newTestRepoStore(t), git)
	_, err := service.ResolveID(database.WithTestMode(context.Background()), 0)
	if err == nil || len(git.Calls) != 0 {
		t.Fatalf("test lease reached checkout: calls=%v error=%v", git.Calls, err)
	}
	fixturePath := t.TempDir()
	git.RepoRoot = fixturePath
	fixture, err := service.Open(authorizedHumanContext(), fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.ResolveID(database.WithTestMode(context.Background()), 0)
	if err != nil || got.Source != "active" || got.Path != fixturePath || got.ID != fixture.ID {
		t.Fatalf("fixture resolution: %+v %v", got, err)
	}

}
