package main

import (
	"context"
	"errors"
	"testing"

	"brand-manager/internal/brands"
	"brand-manager/internal/brands/mocks"
	"brand-manager/internal/styles"
	"github.com/stretchr/testify/require"
)

type missingStyle struct{ styles.Store }

func (missingStyle) GetStyle(context.Context, string) (styles.ContainerStyle, error) {
	return styles.ContainerStyle{}, styles.ErrNotFound{Name: "missing"}
}

func TestCandidateBrandReferenceKeepsTheMarkWhenOptionalStyleIsGone(t *testing.T) {
	repo := &mocks.FakeRepository{}
	repo.Seed(brands.Brand{ID: "river", Name: "River", Slug: "river-logo", MarkAssetID: "mark", ContainerStyleID: "missing", Identity: brands.Identity{DisplayName: "River Studio"}})
	resolver := brandContext{brands: brands.NewService(repo, &mocks.FakeVersionRepository{}, nil), styles: styles.NewService(missingStyle{})}
	got, err := resolver.Resolve(t.Context(), " River-Logo ")
	require.NoError(t, err)
	require.Equal(t, "river", got.ID)
	require.Equal(t, "River Studio", got.Name)
	require.Equal(t, "mark", got.MarkAssetID)
	repo.GetErr = errors.New("brand index offline")
	_, err = resolver.Resolve(t.Context(), "river-logo")
	require.ErrorIs(t, err, repo.GetErr)
}
