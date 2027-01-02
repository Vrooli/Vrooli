package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

type integrationDirectoryResponse struct {
	Total   int `json:"total"`
	Results []struct {
		CatalogID   string `json:"catalog_id"`
		Kind        string `json:"kind"`
		Trust       string `json:"trust"`
		SourceName  string `json:"source_name"`
		SourceURL   string `json:"source_url"`
		LicenseURL  string `json:"license_url"`
		ToolMatches []struct {
			Name string `json:"name"`
		} `json:"tool_matches"`
	} `json:"results"`
}

func getIntegrationDirectory(t *testing.T, query string) integrationDirectoryResponse {
	t.Helper()
	previousLimiter := rateLimiter
	rateLimiter = &RateLimiter{clients: make(map[string]*ClientRateInfo)}
	t.Cleanup(func() { rateLimiter = previousLimiter })
	request := httptest.NewRequest("GET", "/api/v1/integrations?q="+query, nil)
	response := httptest.NewRecorder()
	setupRouter().ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("GET /api/v1/integrations?q=%s: status=%d body=%s", query, response.Code, response.Body.String())
	}
	var result integrationDirectoryResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode integration directory: %v", err)
	}
	return result
}

func TestIntegrationDirectoryFindsManagedFirecrawlAndMCP(t *testing.T) {
	result := getIntegrationDirectory(t, "firecrawl")
	if result.Total < 2 {
		t.Fatalf("Firecrawl should expose managed API and MCP choices; got %d results", result.Total)
	}
	seen := map[string]string{}
	for _, entry := range result.Results {
		seen[entry.CatalogID] = entry.Trust
	}
	if seen["hub.firecrawl"] != "built_in" || seen["mcp.firecrawl"] != "built_in" {
		t.Fatalf("Firecrawl managed choices missing or misclassified: %#v", seen)
	}
}

func TestIntegrationDirectorySearchesToolNames(t *testing.T) {
	result := getIntegrationDirectory(t, "tool:firecrawl_search")
	for _, entry := range result.Results {
		if entry.CatalogID != "mcp.firecrawl" {
			continue
		}
		for _, tool := range entry.ToolMatches {
			if tool.Name == "firecrawl_search" {
				return
			}
		}
	}
	t.Fatalf("tool search did not return the Firecrawl search tool: %#v", result.Results)
}

func TestIntegrationDirectoryPreservesExternalSourceAttributionAndTrust(t *testing.T) {
	result := getIntegrationDirectory(t, "source:community")
	if result.Total == 0 {
		t.Fatalf("community directory is empty")
	}
	for _, entry := range result.Results {
		if entry.Kind == "community" && (entry.Trust != "unreviewed" || !strings.Contains(entry.SourceName, "@RitOnchain") || !strings.Contains(entry.SourceURL, "RitOnchain/awesome-free-ai-apis") || !strings.Contains(entry.LicenseURL, "creativecommons.org/licenses/by/4.0")) {
			t.Fatalf("external community entry lost scoped attribution or unreviewed trust: %+v", entry)
		}
	}
}
