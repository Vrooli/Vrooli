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

func TestSingleCatalogScopeIsTypedAndCannotOverrideExplicitSelection(t *testing.T) {
	const template = `{"scenario":"{{scenario_scope:catalog}}","query":"{{query}}"}`
	const query = "{{scenario_scope:other}}"
	for scope, want := range map[string]string{"": "catalog", "global": "catalog", "scenario:test-genie": "test-genie"} {
		body, err := RenderBodyWithScope(template, query, 5, "workflow.test", scope)
		require.NoError(t, err)
		require.JSONEq(t, `{"scenario":"`+want+`","query":"{{scenario_scope:other}}"}`, body)
	}
	for _, scope := range []string{"scenario:../other", "scenario:one/other", "path:catalog", "scenario:", "scenario:UPPER"} {
		_, err := RenderBodyWithScope(template, query, 5, "workflow.test", scope)
		require.Error(t, err)
	}
	for _, token := range []string{"{{scenario_scope}}", "{{scenario_scope:}}", "{{scenario_scope:../other}}", "{{scenario_scopeX}}"} {
		_, err := RenderBody(`{"scenario":"`+token+`"}`, query, 5, "workflow.test")
		require.Error(t, err)
	}
}
