package catalog

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"react-component-library/internal/components"
	componentmocks "react-component-library/internal/components/mocks"
)

func TestResolveAssetSupportsLibraryAndCatalogIdentities(t *testing.T) {
	ctx := context.Background()
	repo := componentmocks.NewFakeRepository()
	_, err := repo.Upsert(ctx, components.UpsertInput{
		CatalogID: "controls.button", LibraryID: "react-component-library:Button", DisplayName: "Button",
	})
	require.NoError(t, err)
	assets := components.NewService(repo)

	byLibrary, err := resolveAsset(ctx, assets, "react-component-library:Button")
	require.NoError(t, err)
	require.Equal(t, "controls.button", byLibrary.CatalogID)
	byCatalog, err := resolveAsset(ctx, assets, "controls.button")
	require.NoError(t, err)
	require.Equal(t, "react-component-library:Button", byCatalog.LibraryID)
	_, err = resolveAsset(ctx, assets, "controls.missing")
	require.ErrorContains(t, err, `asset "controls.missing" is not indexed`)
}
