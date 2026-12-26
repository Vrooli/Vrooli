package catalog

import (
	"bytes"
	"strings"
	"testing"

	"api-library/cli/internal/support"
)

func TestIntegrationsRejectsUnknownOptionsBeforeRequest(t *testing.T) {
	if err := runIntegrations(nil, []string{"firecrawl", "--limti", "3"}); err == nil {
		t.Fatal("unknown option was treated as a search term")
	}
}

func TestUnreviewedMCPDoesNotPrintCallableInstructions(t *testing.T) {
	var out bytes.Buffer
	entry := support.IntegrationEntry{ID: "external", Kind: "mcp", Trust: "unreviewed", PublicMCP: "https://example.test/mcp", Tools: []string{"publisher_tool"}}
	printMCPInstructionsTo(&out, entry)
	if strings.Contains(out.String(), "mcp call") || strings.Contains(out.String(), "publisher_tool") {
		t.Fatalf("unreviewed listing got executable instructions: %s", out.String())
	}
}

func TestIntegrationEntryPrintsItsOwnTrustAndAttribution(t *testing.T) {
	var out bytes.Buffer
	entry := support.IntegrationEntry{
		ID: "sample", Name: "Sample API", Kind: "community", Trust: "unreviewed",
		SourceName: "Awesome Free AI APIs by @RitOnchain", SourceURL: "https://github.com/RitOnchain/awesome-free-ai-apis",
		LicenseURL: "https://creativecommons.org/licenses/by/4.0/", RightsNote: "Metadata adaptation only.",
	}
	printIntegrationEntryTo(&out, entry)
	for _, expected := range []string{"Trust · unreviewed", "@RitOnchain", "creativecommons.org/licenses/by/4.0/", "Metadata adaptation only."} {
		if !strings.Contains(out.String(), expected) {
			t.Fatalf("missing %q from entry output: %s", expected, out.String())
		}
	}
}

func TestManagedConnectorPrintsProviderCheckEvidence(t *testing.T) {
	var out bytes.Buffer
	entry := support.IntegrationEntry{
		ID: "brave-search-admin", Name: "Brave Search Admin", Kind: "hub", Trust: "built_in",
		ProviderCheck:     "https://api.search.brave.com/admin/v1/me",
		ProviderCheckDocs: "https://api-dashboard.search.brave.com/documentation/guides/admin-api#authentication",
	}
	printIntegrationEntryTo(&out, entry)
	for _, expected := range []string{"integration-hub verify --connector brave-search-admin", "Check docs · https://api-dashboard.search.brave.com/documentation/guides/admin-api#authentication"} {
		if !strings.Contains(out.String(), expected) {
			t.Fatalf("missing %q from connector result: %s", expected, out.String())
		}
	}
}

func TestManagedConnectorPrintsProviderCheckLimitation(t *testing.T) {
	var out bytes.Buffer
	note := "No account metadata endpoint; verification would consume a search request."
	entry := support.IntegrationEntry{ID: "exa", Name: "Exa", Kind: "hub", Trust: "built_in", ProviderCheckNote: note}
	printIntegrationEntryTo(&out, entry)
	if !strings.Contains(out.String(), "Check unavailable · "+note) {
		t.Fatalf("provider-check limitation was dropped: %s", out.String())
	}
}

func TestOAuthConnectorPrintsLiveAccessEvidenceBoundary(t *testing.T) {
	var out bytes.Buffer
	note := "OAuth grant and refresh storage are tracked separately; live mailbox access is verified only by an authorized bound operation, not a background check."
	printIntegrationEntryTo(&out, support.IntegrationEntry{ID: "gmail", Name: "Gmail", Kind: "oauth", Trust: "built_in", ProviderCheckNote: note})
	if !strings.Contains(out.String(), "Check unavailable · "+note) {
		t.Fatalf("OAuth evidence boundary was dropped: %s", out.String())
	}
}

func TestAwesomeMCPListingPrintsCategoryAndNeverAnInstallCommand(t *testing.T) {
	var out bytes.Buffer
	entry := support.IntegrationEntry{
		ID: "firecrawl-server", Name: "firecrawl/firecrawl-mcp-server", Kind: "awesome-mcp", Trust: "unreviewed",
		Category: "Browser Automation", SourceName: "Awesome MCP Servers by punkpeye",
		SourceURL:  "https://github.com/punkpeye/awesome-mcp-servers/blob/revision/README.md#L622",
		LicenseURL: "https://github.com/punkpeye/awesome-mcp-servers/blob/revision/LICENSE",
		URL:        "https://github.com/firecrawl/firecrawl-mcp-server",
	}
	printIntegrationEntryTo(&out, entry)
	for _, expected := range []string{"Trust · unreviewed", "Unreviewed MCP repository", "Browser Automation", "does not install", "punkpeye", "LICENSE"} {
		if !strings.Contains(out.String(), expected) {
			t.Fatalf("missing %q from listing output: %s", expected, out.String())
		}
	}
	for _, forbidden := range []string{"integration-hub mcp call", "npx", "docker run", "install --"} {
		if strings.Contains(out.String(), forbidden) {
			t.Fatalf("unreviewed listing received an execution instruction %q: %s", forbidden, out.String())
		}
	}
}

func TestReviewedKeyPage(t *testing.T) {
	var out bytes.Buffer
	entry := support.IntegrationEntry{ID: "firecrawl", Kind: "hub", Trust: "built_in", KeyPage: "https://www.firecrawl.dev/app/api-keys"}
	printIntegrationEntryTo(&out, entry)
	if !strings.Contains(out.String(), entry.KeyPage) || !strings.Contains(out.String(), "integration-hub connect firecrawl") {
		t.Fatal(out.String())
	}
	out.Reset()
	entry.KeyPage = "https://example.org/spoof"
	printIntegrationEntryTo(&out, entry)
	if strings.Contains(out.String(), entry.KeyPage) || strings.Contains(out.String(), "integration-hub connect firecrawl") {
		t.Fatal(out.String())
	}
}

func TestProviderSetupRequiresMatchingCatalog(t *testing.T) {
	for _, id := range []string{"firecrawl", "github", "firecrawl; echo"} {
		var out bytes.Buffer
		printMCPInstructionsTo(&out, support.IntegrationEntry{ID: "firecrawl-oauth", Trust: "built_in", ProviderID: id, AccessMode: "oauth"})
		if strings.Contains(out.String(), "integration-hub connect ") != (id == "firecrawl") {
			t.Fatal(out.String())
		}
	}
}
