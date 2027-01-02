package hosted_test

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttptest"

	"github.com/vrooli/api-core/hostedsearch"
	"web-search/internal/livesearch"
)

func TestHostedProviders(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint, header, credential, response, request string
		newClient                                             func(string, hostedsearch.Doer) livesearch.Provider
	}{
		{
			name: "tavily", endpoint: "https://api.tavily.com/search", header: "Authorization", credential: "Bearer fixture",
			newClient: hostedsearch.NewTavily, response: `{"results":[{"url":"https://example.org","title":"Example","content":"first second"}]}`,
			request: `{"query":"example","max_results":1,"search_depth":"basic","include_answer":false,"include_raw_content":false}`,
		},
		{
			name: "brave-search", endpoint: "https://api.search.brave.com/res/v1/web/search", header: "X-Subscription-Token", credential: "fixture",
			newClient: hostedsearch.NewBrave, response: `{"web":{"results":[{"url":"https://example.org","title":"Example","description":"first second"}]}}`,
			request: `{"q":"example","count":1,"text_decorations":false,"extra_snippets":false}`,
		},
		{
			name: "exa", endpoint: "https://api.exa.ai/search", header: "X-API-Key", credential: "fixture",
			newClient: hostedsearch.NewExa,
			response:  `{"results":[{"url":"https://example.org","title":"Example","highlights":["first","second"]}]}`,
			request:   `{"query":"example","numResults":1,"contents":{"highlights":true}}`,
		},
		{
			name: "firecrawl", endpoint: "https://api.firecrawl.dev/v2/search", header: "Authorization", credential: "Bearer fixture",
			newClient: hostedsearch.NewFirecrawl,
			response:  `{"success":true,"data":{"web":[{"url":"https://example.org","title":"Example","description":"first second"}]}}`,
			request:   `{"query":"example","limit":1,"sources":[{"type":"web"}],"domainTools":false}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doer := &apihttptest.FakeDoer{}
			doer.AddResponse(http.StatusOK, []byte(tc.response))
			provider := tc.newClient("fixture", doer)
			page, err := provider.Search(t.Context(), "example", 1)
			require.NoError(t, err)
			require.Equal(t, []livesearch.RawResult{{
				URL: "https://example.org", Title: "Example", Content: "first second", Engine: tc.name,
			}}, page.Results)
			require.Len(t, doer.Requests, 1)
			req := doer.Requests[0]
			require.Equal(t, http.MethodPost, req.Method)
			require.Equal(t, tc.endpoint, req.URL.String())
			require.Equal(t, tc.credential, req.Header.Get(tc.header))
			raw, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.JSONEq(t, tc.request, string(raw))
		})
	}
}

func TestFirecrawlDistinguishesEmptyResultsFromIncompleteCoverage(t *testing.T) {
	doer := &apihttptest.FakeDoer{}
	doer.AddResponse(http.StatusOK, []byte(`{"success":true,"data":{"web":[]}}`))
	doer.AddResponse(http.StatusOK, []byte(`{"success":true,"data":{"web":[{"url":"https://example.org"}]},"warning":"provider details"}`))
	doer.AddResponse(http.StatusOK, []byte(`{"success":true,"data":{}}`))
	provider := hostedsearch.NewFirecrawl("fixture", doer)

	page, err := provider.Search(t.Context(), "example", 1)
	require.NoError(t, err)
	require.Empty(t, page.Results)
	require.Empty(t, page.UnresponsiveEngines)

	page, err = provider.Search(t.Context(), "example", 1)
	require.NoError(t, err)
	require.Len(t, page.Results, 1)
	require.Equal(t, []livesearch.EngineIssue{{
		Engine: "firecrawl", Reason: "upstream reported a search warning",
	}}, page.UnresponsiveEngines)

	_, err = provider.Search(t.Context(), "example", 1)
	require.EqualError(t, err, "firecrawl: search response missing web results")
}

func TestFirecrawlUnsuccessfulResponseIsAnError(t *testing.T) {
	doer := &apihttptest.FakeDoer{}
	doer.AddResponse(http.StatusOK, []byte(`{"success":false,"error":"account details"}`))
	_, err := hostedsearch.NewFirecrawl("fixture", doer).Search(t.Context(), "example", 1)
	require.EqualError(t, err, "firecrawl: unsuccessful search response")
}

func TestResearchProviderFailureAndLimits(t *testing.T) {
	for _, tc := range []struct {
		name, empty, limit string
		build              func(string, hostedsearch.Doer) livesearch.Provider
	}{
		{"tavily", `{"results":[]}`, `"max_results":20`, hostedsearch.NewTavily},
		{"brave-search", `{"web":{"results":[]}}`, `"count":20`, hostedsearch.NewBrave},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doer := &apihttptest.FakeDoer{}
			doer.AddResponse(200, []byte(tc.empty))
			doer.AddResponse(200, []byte(`{"error":"private"}`))
			doer.AddResponse(429, []byte("private"))
			p := tc.build("fixture", doer)
			page, err := p.Search(t.Context(), "example", 500)
			require.NoError(t, err)
			require.Empty(t, page.Results)
			raw, err := io.ReadAll(doer.Requests[0].Body)
			require.NoError(t, err)
			require.Contains(t, string(raw), tc.limit)
			for range 2 {
				_, err = p.Search(t.Context(), "example", 3)
				require.Error(t, err)
				require.NotContains(t, err.Error(), "private")
			}
			require.Len(t, doer.Requests, 3)
		})
	}
}
