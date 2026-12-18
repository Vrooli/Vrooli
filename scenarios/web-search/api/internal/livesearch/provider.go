package livesearch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/vrooli/api-core/hostedsearch"
)

type Provider = hostedsearch.Provider
type RawResult = hostedsearch.RawResult
type EngineIssue = hostedsearch.EngineIssue
type SearchPage = hostedsearch.SearchPage
type UpstreamStatusError = hostedsearch.UpstreamStatusError

// NamedProvider is one explicitly selected upstream in a live-search fan-out.
type NamedProvider struct {
	Name     string
	Provider Provider
}

// ProviderBudget reports how many upstream calls a logical query will make.
type ProviderBudget interface {
	ProviderCallsPerSearch() int
}

// FanoutProvider queries selected providers concurrently and fairly interleaves
// their ranked results. Provider ranks are not comparable, so it never merges
// their numeric scores. A failed provider is surfaced as a partial-result issue
// when another provider succeeds.
type FanoutProvider struct {
	providers []NamedProvider
}

// NewFanoutProvider constructs a provider that merges explicitly selected sources.
func NewFanoutProvider(providers []NamedProvider) *FanoutProvider {
	return &FanoutProvider{providers: append([]NamedProvider(nil), providers...)}
}

func (p *FanoutProvider) ProviderCallsPerSearch() int {
	calls := 0
	for _, entry := range p.providers {
		if entry.Provider != nil {
			calls++
		}
	}
	return calls
}

func (p *FanoutProvider) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	if len(p.providers) == 0 {
		return SearchPage{}, errors.New("live search has no configured providers")
	}
	type outcome struct {
		page SearchPage
		err  error
	}
	outcomes := make([]outcome, len(p.providers))
	var wg sync.WaitGroup
	for i, entry := range p.providers {
		wg.Add(1)
		go func(i int, entry NamedProvider) {
			defer wg.Done()
			if entry.Provider == nil {
				outcomes[i].err = fmt.Errorf("%s: provider is unavailable", entry.Name)
				return
			}
			outcomes[i].page, outcomes[i].err = entry.Provider.Search(ctx, query, limit)
		}(i, entry)
	}
	wg.Wait()

	page := SearchPage{}
	var failures []error
	succeeded := 0
	for i, result := range outcomes {
		if result.err != nil {
			name := strings.TrimSpace(p.providers[i].Name)
			if name == "" {
				name = "provider"
			}
			page.UnresponsiveEngines = append(page.UnresponsiveEngines, EngineIssue{Engine: name, Reason: "provider query failed"})
			failures = append(failures, fmt.Errorf("%s: %w", name, result.err))
		}
		if result.err == nil {
			succeeded++
		}
		outcomes[i].page.Results = deduplicateProviderResults(result.page.Results)
		page.UnresponsiveEngines = append(page.UnresponsiveEngines, result.page.UnresponsiveEngines...)
	}
	if succeeded == 0 {
		for _, result := range outcomes {
			if len(result.page.Results) > 0 {
				succeeded++
				break
			}
		}
		if succeeded == 0 {
			return SearchPage{}, errors.Join(failures...)
		}
	}

	seen := make(map[string]struct{}, limit)
	for offset := 0; len(page.Results) < limit; offset++ {
		added := false
		hasMore := false
		for _, result := range outcomes {
			if offset >= len(result.page.Results) {
				continue
			}
			hasMore = true
			hit := result.page.Results[offset]
			key := strings.TrimSpace(hit.URL)
			if key != "" {
				if _, duplicate := seen[key]; duplicate {
					continue
				}
				seen[key] = struct{}{}
			}
			page.Results = append(page.Results, hit)
			added = true
			if len(page.Results) == limit {
				break
			}
		}
		if !added && !hasMore {
			break
		}
	}
	return page, nil
}

// deduplicateProviderResults keeps each provider's first URL position and its
// highest-scored occurrence, without comparing scores across providers.
func deduplicateProviderResults(results []RawResult) []RawResult {
	out := make([]RawResult, 0, len(results))
	positions := make(map[string]int, len(results))
	for _, result := range results {
		key := strings.TrimSpace(result.URL)
		if key == "" {
			out = append(out, result)
			continue
		}
		if index, exists := positions[key]; exists {
			if result.Score > out[index].Score {
				out[index] = result
			}
			continue
		}
		positions[key] = len(out)
		out = append(out, result)
	}
	return out
}
