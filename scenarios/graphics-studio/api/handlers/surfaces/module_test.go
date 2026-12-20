package surfaces

import (
	"context"
	"testing"

	"graphics-studio/internal/catalog"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	db "github.com/vrooli/api-core/databasetest"
	surfacesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/graphics-studio/v1/surfaces"
)

func TestListSurfacesPublishesTheDeliveryContract(t *testing.T) {
	sqlDB := db.NewSQLite(t)
	_, err := sqlDB.Exec(catalog.Schema())
	require.NoError(t, err)
	store := catalog.NewStore(sqlDB)
	require.NoError(t, store.Seed(context.Background()))

	h := &handler{store: store}
	response, err := h.ListSurfaces(context.Background(), connect.NewRequest(&surfacesv1.ListSurfacesRequest{}))
	require.NoError(t, err)

	want := map[string]struct {
		width, height int32
		source        string
	}{
		"app-store-6.9-screenshot":     {1320, 2868, "developer.apple.com/help/app-store-connect"},
		"social.instagram-square":      {1080, 1080, "business.facebook.com/business/ads-guide"},
		"social.linkedin-single-image": {1200, 628, "linkedin.com/help/linkedin/answer/a426534"},
		"social.x-image":               {1200, 675, "business.x.com"},
		"social.tiktok-in-feed":        {1080, 1920, "ads.tiktok.com"},
		"poster.cover":                 {1080, 1440, "L13.110"},
		"poster.tall":                  {1214, 2048, "L13.110"},
		"poster.feed":                  {1080, 1350, "L13.110"},
	}
	found := make(map[string]bool, len(want))
	for _, surface := range response.Msg.Surfaces {
		expected, ok := want[surface.GetId()]
		if !ok {
			continue
		}
		found[surface.GetId()] = true
		require.Equal(t, expected.width, surface.GetWidth(), surface.GetId())
		require.Equal(t, expected.height, surface.GetHeight(), surface.GetId())
		require.Contains(t, surface.GetAuthority(), expected.source, surface.GetId())
		require.Equal(t, "2026-12-11", surface.GetConfirmedOn(), surface.GetId())
		require.NotEmpty(t, surface.GetFormats(), surface.GetId())
		require.Positive(t, surface.GetDpi(), surface.GetId())
		if surface.GetId() == "social.tiktok-in-feed" {
			require.Len(t, surface.GetSafeZones(), 2)
		}
	}
	require.Equal(t, len(want), len(found), "surface list must publish every new cited delivery surface")
}
