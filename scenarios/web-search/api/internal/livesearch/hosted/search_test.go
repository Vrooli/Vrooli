package hosted_test

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttptest"

	"web-search/internal/httpc"
	"web-search/internal/livesearch"
	"web-search/internal/livesearch/hosted"
)

func TestHostedProviders(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint, header, credential, response, request string
		newClient                                             func(string, httpc.Doer) livesearch.Provider
	}{
		{
			name: "exa", endpoint: "https://api.exa.ai/search", header: "X-API-Key", credential: "fixture",
			newClient: hosted.NewExa,
			response:  `{"results":[{"url":"https://example.org","title":"Example","highlights":["first","second"]}]}`,
			request:   `{"query":"example","numResults":1,"contents":{"highlights":true}}`,
		},
		{
			name: "firecrawl", endpoint: "https://api.firecrawl.dev/v2/search", header: "Authorization", credential: "Bearer fixture",
			newClient: hosted.NewFirecrawl,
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
	provider := hosted.NewFirecrawl("fixture", doer)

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
	_, err := hosted.NewFirecrawl("fixture", doer).Search(t.Context(), "example", 1)
	require.EqualError(t, err, "firecrawl: unsuccessful search response")
}
