package discovery

import "testing"

func TestDirectorySearchRanksSpecificFieldsAndKeepsTrustSeparate(t *testing.T) {
	for _, tc := range []struct {
		query string
		first string
	}{
		{"openalex scholarly", "scholarly.openalex"},
		{"firecrawl scraping", "hub.firecrawl"},
		{"google search console", "openapi.googleapis.com:searchconsole"},
	} {
		result, err := Search(tc.query)
		if err != nil || len(result.Results) == 0 || result.Results[0].CatalogID != tc.first {
			t.Fatalf("%q first result = %#v, err=%v; want %s", tc.query, result.Results, err, tc.first)
		}
		for _, row := range result.Results {
			if row.Score < 0 || row.Score > 1 {
				t.Fatalf("%q returned invalid score for %s: %v", tc.query, row.CatalogID, row.Score)
			}
		}
		if tc.query == "google search console" {
			foundMCP := false
			for _, row := range result.Results {
				if row.CatalogID == "mcp.gsc" {
					foundMCP = row.Trust == "built_in"
				}
			}
			if !foundMCP {
				t.Fatal("ranking hid the built-in MCP option")
			}
		}
	}

	result, err := Search("trust:unreviewed source:community")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range result.Results {
		if row.Score != 0 || row.Trust != "unreviewed" {
			t.Fatalf("trust filter affected lexical relevance: %#v", row)
		}
	}
}
