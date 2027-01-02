package main

import (
	"context"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttptest"

	livesearchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/livesearch"
	handler "web-search/handlers/livesearch"
	"web-search/internal/livesearch"
)

func TestConfiguredHostedProvidersFlowThroughServiceAndConnect(t *testing.T) {
	for _, tc := range []struct {
		name, response, header string
	}{
		{
			name: "perplexity", header: "Authorization", response: `{"results":[{"url":"https://example.org/article","title":"Example article","snippet":"A useful search result."}]}`,
		}, {
			name: "semantic-scholar", header: "x-api-key", response: `{"data":[{"url":"https://example.org/article","title":"Example article","abstract":"A useful search result."}]}`,
		}, {
			name: "tavily", header: "Authorization",
			response: `{"results":[{"url":"https://example.org/article","title":"Example article","content":"A useful search result."}]}`,
		},
		{
			name: "brave-search", header: "X-Subscription-Token",
			response: `{"web":{"results":[{"url":"https://example.org/article","title":"Example article","description":"A useful search result."}]}}`,
		},
		{
			name:     "exa",
			response: `{"results":[{"url":"https://example.org/article","title":"Example article","highlights":["A useful search result."]}]}`,
			header:   "X-API-Key",
		},
		{
			name:     "firecrawl",
			response: `{"success":true,"data":{"web":[{"url":"https://example.org/article","title":"Example article","description":"A useful search result."}]}}`,
			header:   "Authorization",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{
				"WEB_SEARCH_LIVE_PROVIDER": tc.name,
				"BRAVE_SEARCH_API_KEY":     "fixture-key",
				"PERPLEXITY_API_KEY":       "fixture-key", "SEMANTIC_SCHOLAR_API_KEY": "fixture-key",
				"TAVILY_API_KEY":    "fixture-key",
				"EXA_API_KEY":       "fixture-key",
				"FIRECRAWL_API_KEY": "fixture-key",
			}
			getenv := func(key string) string { return env[key] }
			doer := &apihttptest.FakeDoer{}
			doer.AddResponse(http.StatusOK, []byte(tc.response))

			provider, err := configuredLiveProviderWithDoer(getenv, doer)
			require.NoError(t, err)
			service := livesearch.NewService(livesearch.Deps{
				Client: livesearch.NewFanoutProvider([]livesearch.NamedProvider{{Name: selectedLiveProviderName(getenv), Provider: provider}}),
			})
			connectHandler := handler.NewConnectHandler(handler.Deps{Service: service})

			response, err := connectHandler.Search(context.Background(), connect.NewRequest(&livesearchv1.SearchRequest{
				Query: "example article",
				Limit: 3,
			}))
			require.NoError(t, err)
			require.Len(t, response.Msg.Results, 1)
			require.Equal(t, "https://example.org/article", response.Msg.Results[0].Url)
			require.Equal(t, "Example article", response.Msg.Results[0].Title)
			require.Equal(t, "A useful search result.", response.Msg.Results[0].Snippet)
			require.Equal(t, tc.name, response.Msg.Results[0].Engine)
			require.False(t, response.Msg.Degraded)
			require.Len(t, doer.Requests, 1)
			if tc.header == "Authorization" {
				require.Equal(t, "Bearer fixture-key", doer.Requests[0].Header.Get(tc.header))
			} else {
				require.Equal(t, "fixture-key", doer.Requests[0].Header.Get(tc.header))
			}
		})
	}
}
