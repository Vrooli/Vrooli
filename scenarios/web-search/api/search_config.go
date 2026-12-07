package main

import (
	"fmt"
	"log"
	"sort"
	"strings"

	aisearchpkg "github.com/vrooli/ai-go/search"
	"web-search/internal/httpc"
	"web-search/internal/livesearch"
	"web-search/internal/livesearch/hosted"
	"web-search/internal/livesearch/searxng"
)

type environmentLookup func(string) string

func selectedLiveProviderName(getenv environmentLookup) string {
	name := strings.ToLower(strings.TrimSpace(getenv("WEB_SEARCH_LIVE_PROVIDER")))
	if name == "" {
		return "searxng"
	}
	return name
}

// liveProviderByName owns the supported provider and credential rules. Hosted
// providers are constructed only when explicitly named by the primary selector
// or the additional-provider opt-in list.
func liveProviderByName(name string, getenv environmentLookup) (livesearch.Provider, error) {
	return liveProviderByNameWithDoer(name, getenv, nil)
}

func liveProviderByNameWithDoer(name string, getenv environmentLookup, doer httpc.Doer) (livesearch.Provider, error) {
	switch name {
	case "searxng":
		return searxng.NewClient(getenv("SEARXNG_URL"), doer), nil
	case "exa":
		key := strings.TrimSpace(getenv("EXA_API_KEY"))
		if key == "" {
			return nil, fmt.Errorf("exa requires EXA_API_KEY")
		}
		return hosted.NewExa(key, doer), nil
	case "firecrawl":
		key := strings.TrimSpace(getenv("FIRECRAWL_API_KEY"))
		if key == "" {
			return nil, fmt.Errorf("firecrawl requires FIRECRAWL_API_KEY")
		}
		return hosted.NewFirecrawl(key, doer), nil
	default:
		return nil, fmt.Errorf("unknown live search provider %q", name)
	}
}

// configuredLiveProvider selects one primary upstream. Hosted providers are
// never selected just because credentials happen to exist in the environment.
func configuredLiveProvider(getenv environmentLookup) (livesearch.Provider, error) {
	return liveProviderByName(selectedLiveProviderName(getenv), getenv)
}

func configuredLiveProviderWithDoer(getenv environmentLookup, doer httpc.Doer) (livesearch.Provider, error) {
	return liveProviderByNameWithDoer(selectedLiveProviderName(getenv), getenv, doer)
}

// explicitLiveProviders constructs only named, credentialed hosted providers.
// SearXNG is the always-present base unless selected as the primary provider;
// hosted calls require an explicit list to avoid accidental paid requests.
func explicitLiveProviders(getenv environmentLookup) (map[string]livesearch.Provider, []error) {
	return explicitLiveProvidersWithDoer(getenv, nil)
}

func explicitLiveProvidersWithDoer(getenv environmentLookup, doer httpc.Doer) (map[string]livesearch.Provider, []error) {
	selected := strings.Split(getenv("WEB_SEARCH_EXPLICIT_PROVIDERS"), ",")
	providers := make(map[string]livesearch.Provider)
	issues := make([]error, 0)
	seen := make(map[string]struct{}, len(selected))
	for _, value := range selected {
		name := strings.ToLower(strings.TrimSpace(value))
		if name == "" || name == "searxng" {
			continue
		}
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		provider, err := liveProviderByNameWithDoer(name, getenv, doer)
		if err != nil {
			issues = append(issues, err)
			continue
		}
		providers[name] = provider
	}
	return providers, issues
}

func namedLiveProviders(primaryName string, primary livesearch.Provider, extras map[string]livesearch.Provider) []livesearch.NamedProvider {
	entries := []livesearch.NamedProvider{{Name: primaryName, Provider: primary}}
	names := make([]string, 0, len(extras))
	for name := range extras {
		if name != primaryName {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		entries = append(entries, livesearch.NamedProvider{Name: name, Provider: extras[name]})
	}
	return entries
}

// defaultFindingsTuning is the dense search recipe for the findings corpus:
// default dense embeddings with the asymmetric task prefix, cross-encoder rerank with
// RRF blend (junk rejection without burying a strongly-retrieved claim), and
// the zero floor band. It mirrors cli-health's measured-best production recipe.
func defaultFindingsTuning() aisearchpkg.TuningConfig {
	return aisearchpkg.TuningConfig{
		Engine:          "dense",
		EmbedModel:      aisearchpkg.DefaultEmbedModel,
		EmbedTaskPrefix: true,
		RerankEnabled:   true,
		RerankBlend:     true,
		RerankShortlist: 50,
	}.WithDefaults()
}

// loadFindingsTuning reads the findings provider's tuning from the scenario's
// .vrooli/search.json (the SSOT) when it exists, falling back to the code
// default so the API boots before the federation provider block is authored.
func loadFindingsTuning(searchJSONPath, providerID string) aisearchpkg.TuningConfig {
	file, err := aisearchpkg.LoadSearchFile(searchJSONPath)
	if err != nil {
		log.Printf("[web-search] search.json not loaded (%v); using default findings tuning", err)
		return defaultFindingsTuning()
	}
	provider, ok := file.Provider(providerID)
	if !ok {
		log.Printf("[web-search] provider %q absent from search.json; using default findings tuning", providerID)
		return defaultFindingsTuning()
	}
	return provider.ResolvedTuning()
}
