package searxng_test

import (
	"context"
	"net/http"
	"testing"

	"web-search/internal/livesearch"
	"web-search/internal/livesearch/searxng"

	"github.com/vrooli/api-core/apihttptest"

	"github.com/stretchr/testify/require"
)

// TestHTTPSearxngClientParsesUnresponsiveEngines pins the engine-degradation
// signal: unresponsive_engines rides every SearXNG JSON envelope and was
// previously dropped on the floor (users saw mysteriously bad results with no
// explanation).
func TestHTTPSearxngClientParsesUnresponsiveEngines(t *testing.T) {
	doer := &apihttptest.FakeDoer{}
	doer.AddResponse(http.StatusOK, []byte(`{
		"results": [{"url": "https://a.example", "title": "A", "content": "snippet", "engine": "google", "score": 1.5}],
		"unresponsive_engines": [["duckduckgo", "CAPTCHA"], ["qwant", "parsing error"]]
	}`))

	client := searxng.NewClient("http://searxng.local", doer)
	page, err := client.Search(context.Background(), "query", 5)
	require.NoError(t, err)
	require.Len(t, page.Results, 1)
	require.Equal(t, []livesearch.EngineIssue{
		{Engine: "duckduckgo", Reason: "CAPTCHA"},
		{Engine: "qwant", Reason: "parsing error"},
	}, page.UnresponsiveEngines)
}

func TestHTTPSearxngClientNoUnresponsiveEnginesIsNil(t *testing.T) {
	doer := &apihttptest.FakeDoer{}
	doer.AddResponse(http.StatusOK, []byte(`{"results": [], "unresponsive_engines": []}`))

	client := searxng.NewClient("http://searxng.local", doer)
	page, err := client.Search(context.Background(), "query", 5)
	require.NoError(t, err)
	require.Nil(t, page.UnresponsiveEngines)
}

func TestHTTPSearxngClientMapsCompleteAndSparseResults(t *testing.T) {
	doer := &apihttptest.FakeDoer{}
	doer.AddResponse(http.StatusOK, []byte(`{"results":[
		{"url":"https://example.org/complete","title":"Complete","content":"snippet","engine":"google","score":1.5,"category":"general"},
		{"url":"https://example.org/sparse","title":"Sparse"}
	]}`))

	page, err := searxng.NewClient("http://searxng.local", doer).Search(context.Background(), "query", 5)
	require.NoError(t, err)
	require.Equal(t, []livesearch.RawResult{
		{URL: "https://example.org/complete", Title: "Complete", Content: "snippet", Engine: "google", Score: 1.5, Category: "general"},
		{URL: "https://example.org/sparse", Title: "Sparse"},
	}, page.Results)
}

func TestHTTPSearxngClientToleratesMalformedUnresponsiveEntries(t *testing.T) {
	doer := &apihttptest.FakeDoer{}
	// Mixed shapes: a bare pair, a triple (newer searxng adds a suspended
	// flag), an empty entry, and a non-string engine.
	doer.AddResponse(http.StatusOK, []byte(`{
		"results": [],
		"unresponsive_engines": [["google", "Suspended", true], [], [42, "weird"], ["brave", "rate limited"]]
	}`))

	client := searxng.NewClient("http://searxng.local", doer)
	page, err := client.Search(context.Background(), "query", 5)
	require.NoError(t, err)
	require.Equal(t, []livesearch.EngineIssue{
		{Engine: "google", Reason: "Suspended"},
		{Engine: "brave", Reason: "rate limited"},
	}, page.UnresponsiveEngines)
}
