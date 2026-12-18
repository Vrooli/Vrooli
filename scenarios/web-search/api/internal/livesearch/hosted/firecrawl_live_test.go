//go:build live_firecrawl

package hosted_test

import (
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/hostedsearch"
	"testing"
)

// Explicit opt-in only. Send a public documentation query with no credentials.
func TestFirecrawlPublicSearch(t *testing.T) {
	p, err := hostedsearch.NewFirecrawlKeyless(nil)
	require.NoError(t, err)
	page, err := p.Search(t.Context(), "site:docs.firecrawl.dev MCP", 1)
	require.NoError(t, err)
	require.Len(t, page.Results, 1)
	require.Contains(t, page.Results[0].URL, "docs.firecrawl.dev/")
}
