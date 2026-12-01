package providers

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRenderBodyPreservesLiteralPlaceholdersInQuery(t *testing.T) {
	const query = `Bound "{{limit}}" for {{type}} in {{scope_kind}} with {{scope_value}}`
	body, err := RenderBodyWithScope(
		`{"query":"{{query}}","limit":{{limit}},"type":"{{type}}","scope":"{{scope}}"}`,
		query, 8, "paper", "scenario:web-search",
	)
	require.NoError(t, err)

	var request struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
		Type  string `json:"type"`
		Scope string `json:"scope"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &request))
	require.Equal(t, query, request.Query)
	require.Equal(t, 8, request.Limit)
	require.Equal(t, "paper", request.Type)
	require.Equal(t, "scenario:web-search", request.Scope)
}
