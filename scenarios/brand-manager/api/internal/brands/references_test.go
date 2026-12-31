package brands_test

import (
	"context"
	"errors"
	"testing"

	"brand-manager/internal/brands"
	"brand-manager/internal/brands/mocks"
	"github.com/stretchr/testify/require"
)

func TestReferencePrecedenceAndAmbiguity(t *testing.T) {
	repo := &mocks.FakeRepository{}
	svc := newService(repo, &mocks.FakeVersionRepository{})
	repo.Seed(brands.Brand{ID: "id", Slug: "slug", Name: "Main"})
	repo.Seed(brands.Brand{ID: "other", Slug: "id", Name: "Slug"})
	repo.Seed(brands.Brand{ID: "third", Slug: "id", Name: "Main"})
	for ref, id := range map[string]string{"id": "id", "SLUG": "id", "other": "other"} {
		got, err := svc.ResolveReference(t.Context(), ref)
		require.NoError(t, err)
		require.Equal(t, id, got.ID)
	}
	for _, ref := range []string{"ID", "main", "  "} {
		_, err := svc.ResolveReference(t.Context(), ref)
		require.ErrorAs(t, err, &brands.ErrInvalidBrand{})
	}
	_, err := svc.ResolveReference(t.Context(), "absent")
	require.ErrorAs(t, err, &brands.ErrBrandNotFound{})
}

func TestReferenceDoesNotHideReadFailures(t *testing.T) {
	repo := &mocks.FakeRepository{}
	repo.Seed(brands.Brand{ID: "other", Slug: "target"})
	svc := newService(repo, &mocks.FakeVersionRepository{})
	for _, failure := range []error{context.Canceled, errors.New("database unavailable")} {
		repo.GetErr = failure
		_, err := svc.ResolveReference(t.Context(), "target")
		require.ErrorIs(t, err, failure)
	}
	repo.GetErr = nil
	repo.ListErr = errors.New("aliases unavailable")
	_, err := svc.ResolveReference(t.Context(), "target")
	require.ErrorIs(t, err, repo.ListErr)
}
