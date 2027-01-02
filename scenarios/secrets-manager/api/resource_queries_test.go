package main

import (
	"context"
	"testing"
)

func TestFetchResourceDetail_UsesCanonicalManifestWithoutDB(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	detail, err := fetchResourceDetail(context.Background(), nil, "openrouter")
	if err != nil {
		t.Fatalf("fetchResourceDetail returned error: %v", err)
	}
	if len(detail.Secrets) == 0 {
		t.Fatalf("expected secrets from canonical resource manifest, got none")
	}
	if detail.TotalSecrets != len(detail.Secrets) {
		t.Fatalf("TotalSecrets should equal len(Secrets); got %d vs %d", detail.TotalSecrets, len(detail.Secrets))
	}
}

func TestFetchResourceDetail_EmptyResource(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	if _, err := fetchResourceDetail(context.Background(), nil, ""); err == nil {
		t.Fatal("expected error for empty resource name, got nil")
	}
}

func TestEmptyManifestDoesNotRetrySeed(t *testing.T) {
	root := newManifestFixtureRoot(t)
	t.Setenv("VROOLI_SOURCE_ROOT", root)
	t.Setenv("VROOLI_ROOT", "")
	writeResourceManifest(t, root, "fixture-empty", `{"credentials":{"descriptors":[]}}`)
	detail, err := fetchResourceDetail(t.Context(), openDesktopTestDatabase(t), "fixture-empty")
	if err != nil || len(detail.Secrets) != 0 {
		t.Fatalf("empty resource: %+v, %v", detail, err)
	}
}
