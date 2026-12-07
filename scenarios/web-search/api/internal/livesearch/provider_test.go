package livesearch_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"web-search/internal/livesearch"
)

type providerFixture struct {
	page  livesearch.SearchPage
	err   error
	calls atomic.Int32
}

func (p *providerFixture) Search(context.Context, string, int) (livesearch.SearchPage, error) {
	p.calls.Add(1)
	return p.page, p.err
}

func TestFanoutInterleavesDeduplicatedProviderResults(t *testing.T) {
	first := &providerFixture{page: livesearch.SearchPage{Results: []livesearch.RawResult{
		{URL: "https://same.example", Title: "First provider", Score: 0.2, Engine: "first"},
		{URL: "https://first.example", Title: "First only", Score: 0.9, Engine: "first"},
	}}}
	second := &providerFixture{page: livesearch.SearchPage{Results: []livesearch.RawResult{
		{URL: "https://same.example", Title: "Second provider", Score: 0.99, Engine: "second"},
		{URL: "https://second.example", Title: "Second only", Score: 0.1, Engine: "second"},
	}}}
	provider := livesearch.NewFanoutProvider([]livesearch.NamedProvider{
		{Name: "first", Provider: first}, {Name: "second", Provider: second},
	})

	page, err := provider.Search(t.Context(), "query", 3)
	require.NoError(t, err)
	require.Equal(t, []livesearch.RawResult{
		{URL: "https://same.example", Title: "First provider", Score: 0.2, Engine: "first"},
		{URL: "https://first.example", Title: "First only", Score: 0.9, Engine: "first"},
		{URL: "https://second.example", Title: "Second only", Score: 0.1, Engine: "second"},
	}, page.Results)
	require.EqualValues(t, 1, first.calls.Load())
	require.EqualValues(t, 1, second.calls.Load())
}

func TestFanoutReturnsPartialResultsAndNamesFailedProvider(t *testing.T) {
	working := &providerFixture{page: livesearch.SearchPage{
		Results:             []livesearch.RawResult{{URL: "https://working.example", Title: "Working"}},
		UnresponsiveEngines: []livesearch.EngineIssue{{Engine: "google", Reason: "captcha"}},
	}}
	failed := &providerFixture{err: errors.New("private upstream response detail")}
	provider := livesearch.NewFanoutProvider([]livesearch.NamedProvider{
		{Name: "searxng", Provider: working}, {Name: "exa", Provider: failed},
	})

	page, err := provider.Search(t.Context(), "query", 5)
	require.NoError(t, err)
	require.Equal(t, []livesearch.RawResult{{URL: "https://working.example", Title: "Working"}}, page.Results)
	require.Equal(t, []livesearch.EngineIssue{
		{Engine: "google", Reason: "captcha"},
		{Engine: "exa", Reason: "provider query failed"},
	}, page.UnresponsiveEngines)
	require.NotContains(t, page.UnresponsiveEngines[1].Reason, "private upstream response detail")
}

func TestFanoutKeepsResultsReturnedWithProviderError(t *testing.T) {
	partial := &providerFixture{
		page: livesearch.SearchPage{Results: []livesearch.RawResult{{URL: "https://partial.example", Title: "Partial"}}},
		err:  errors.New("response stream ended early"),
	}
	provider := livesearch.NewFanoutProvider([]livesearch.NamedProvider{{Name: "exa", Provider: partial}})

	page, err := provider.Search(t.Context(), "query", 5)
	require.NoError(t, err)
	require.Equal(t, []livesearch.RawResult{{URL: "https://partial.example", Title: "Partial"}}, page.Results)
	require.Equal(t, []livesearch.EngineIssue{{Engine: "exa", Reason: "provider query failed"}}, page.UnresponsiveEngines)
}

func TestFanoutReportsWhenEveryProviderFails(t *testing.T) {
	first := &providerFixture{err: errors.New("first failure")}
	second := &providerFixture{err: errors.New("second failure")}
	provider := livesearch.NewFanoutProvider([]livesearch.NamedProvider{
		{Name: "first", Provider: first}, {Name: "second", Provider: second},
	})

	page, err := provider.Search(t.Context(), "query", 5)
	require.Error(t, err)
	require.Contains(t, err.Error(), "first")
	require.Contains(t, err.Error(), "second")
	require.Empty(t, page.Results)
}
