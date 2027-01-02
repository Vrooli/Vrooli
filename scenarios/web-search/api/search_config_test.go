package main

import (
	"bytes"
	"log"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"web-search/internal/livesearch"
	"web-search/internal/livesearch/searxng"
)

func TestConfiguredLiveProviderRequiresExplicitSelection(t *testing.T) {
	env := map[string]string{"EXA_API_KEY": "fixture", "FIRECRAWL_API_KEY": "fixture"}
	getenv := func(key string) string { return env[key] }

	provider, err := configuredLiveProvider(getenv)
	require.NoError(t, err)
	require.IsType(t, &searxng.Client{}, provider)
	require.Equal(t, "searxng", selectedLiveProviderName(getenv))

	env["WEB_SEARCH_LIVE_PROVIDER"] = "  EXA  "
	require.Equal(t, "exa", selectedLiveProviderName(getenv))

	for _, name := range []string{"exa", "firecrawl"} {
		env["WEB_SEARCH_LIVE_PROVIDER"] = name
		provider, err := configuredLiveProvider(getenv)
		require.NoError(t, err)
		require.NotNil(t, provider)
	}
	delete(env, "FIRECRAWL_API_KEY")
	_, err = configuredLiveProvider(getenv)
	require.ErrorContains(t, err, "requires FIRECRAWL_API_KEY")

	env["WEB_SEARCH_LIVE_PROVIDER"] = "typo"
	_, err = configuredLiveProvider(getenv)
	require.ErrorContains(t, err, `unknown live search provider "typo"`)
}

func TestExplicitLiveProvidersRequireOptInAndCredentials(t *testing.T) {
	env := map[string]string{"EXA_API_KEY": "fixture", "FIRECRAWL_API_KEY": "fixture"}
	getenv := func(key string) string { return env[key] }
	providers, issues := explicitLiveProviders(getenv)
	require.Empty(t, issues)
	require.Empty(t, providers)

	env["WEB_SEARCH_EXPLICIT_PROVIDERS"] = "searxng,exa,firecrawl,exa"
	providers, issues = explicitLiveProviders(getenv)
	require.Empty(t, issues)
	require.Len(t, providers, 2)
	require.Contains(t, providers, "exa")
	require.Contains(t, providers, "firecrawl")

	delete(env, "FIRECRAWL_API_KEY")
	providers, issues = explicitLiveProviders(getenv)
	require.Len(t, issues, 1)
	require.ErrorContains(t, issues[0], "FIRECRAWL_API_KEY")
	require.Len(t, providers, 1)
	require.Contains(t, providers, "exa")

	env["WEB_SEARCH_EXPLICIT_PROVIDERS"] = "firecrawl,typo,exa"
	providers, issues = explicitLiveProviders(getenv)
	require.Len(t, issues, 2)
	require.ErrorContains(t, issues[0], "FIRECRAWL_API_KEY")
	require.ErrorContains(t, issues[1], "unknown live search provider")
	require.Len(t, providers, 1)
	require.Contains(t, providers, "exa")
}

func TestNamedLiveProvidersAreDeterministicAndDoNotDuplicatePrimary(t *testing.T) {
	primary := &searxng.Client{}
	entries := namedLiveProviders("exa", primary, map[string]livesearch.Provider{
		"zeta": &searxng.Client{},
		"exa":  &searxng.Client{},
		"beta": &searxng.Client{},
	})
	require.Len(t, entries, 3)
	require.Equal(t, []string{"exa", "beta", "zeta"}, []string{entries[0].Name, entries[1].Name, entries[2].Name})
	require.Same(t, primary, entries[0].Provider)
}

func TestKeylessFirecrawlIsExplicit(t *testing.T) {
	env := map[string]string{}
	getenv := func(key string) string { return env[key] }
	providers, issues := explicitLiveProviders(getenv)
	require.Empty(t, providers)
	require.Empty(t, issues)
	env["WEB_SEARCH_EXPLICIT_PROVIDERS"] = "firecrawl-keyless"
	providers, issues = explicitLiveProviders(getenv)
	require.Empty(t, issues)
	require.Contains(t, providers, "firecrawl-keyless")
}

func TestResearchProviderOptIn(t *testing.T) {
	env := map[string]string{"BRAVE_SEARCH_API_KEY": "fixture", "TAVILY_API_KEY": "fixture"}
	getenv := func(k string) string { return env[k] }
	providers, issues := explicitLiveProviders(getenv)
	require.Empty(t, providers)
	require.Empty(t, issues)
	env["WEB_SEARCH_EXPLICIT_PROVIDERS"] = "brave-search, tavily, TAVILY, brave-search"
	providers, issues = explicitLiveProviders(getenv)
	require.Len(t, providers, 2)
	require.Empty(t, issues)
	env["WEB_SEARCH_LIVE_PROVIDER"] = "tavily"
	primary, err := configuredLiveProvider(getenv)
	require.NoError(t, err)
	require.Len(t, namedLiveProviders("tavily", primary, providers), 2)
	delete(env, "TAVILY_API_KEY")
	env["BRAVE_SEARCH_API_KEY"] = "  "
	providers, issues = explicitLiveProviders(getenv)
	require.Empty(t, providers)
	require.Len(t, issues, 2)
	require.ErrorContains(t, issues[0], "BRAVE_SEARCH_API_KEY")
	require.ErrorContains(t, issues[1], "TAVILY_API_KEY")
}

func TestMissingSearchFileExplainsDefaultTuning(t *testing.T) {
	var output bytes.Buffer
	got := loadFindingsTuning(filepath.Join(t.TempDir(), "missing.json"), "findings", log.New(&output, "", 0))
	require.Equal(t, defaultFindingsTuning(), got)
	require.Contains(t, output.String(), "using default findings tuning")
}
