package brandsurface

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPublicReferencesPreserveProxyBase(t *testing.T) {
	base, err := url.Parse("https://example.com/apps/bookshop/")
	require.NoError(t, err)
	for _, ref := range []string{"./public/book.png", "/public/book.png", "public/book.png", "book.png", "./book.png", "/book.png"} {
		head, err := base.Parse(PublicHeadRef(ref))
		require.NoError(t, err)
		require.Equal(t, "/apps/bookshop/public/book.png", head.Path, ref)
		require.Equal(t, "/public/book.png", PublicSocialImageURL(ref), ref)
	}
	manifest, err := base.Parse(PublicHeadRef("site.webmanifest"))
	require.NoError(t, err)
	launch, err := manifest.Parse(ManifestAppRoot)
	require.NoError(t, err)
	require.Equal(t, base.String(), launch.String())
}
