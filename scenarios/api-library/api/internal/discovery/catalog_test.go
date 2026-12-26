package discovery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSnapshotManifestVerifiesExactBundledBytes(t *testing.T) {
	artifacts := map[string][]byte{
		"community.json":   []byte("community snapshot"),
		"openapi.json":     []byte("OpenAPI snapshot"),
		"public_apis.json": []byte("Public APIs snapshot"),
		"awesome_mcp.json": []byte("Awesome MCP snapshot"),
	}
	manifest := make(map[string]string, len(artifacts))
	for name, raw := range artifacts {
		digest := sha256.Sum256(raw)
		manifest[name] = formatSnapshotDigest(hex.EncodeToString(digest[:]))
	}
	encoded, err := json.Marshal(manifest)
	if err != nil || verifySnapshotArtifacts(encoded, artifacts) != nil {
		t.Fatal("valid artifact manifest rejected", err)
	}
	artifacts["community.json"] = []byte("modified snapshot")
	if err := verifySnapshotArtifacts(encoded, artifacts); err == nil {
		t.Fatal("modified snapshot bytes passed integrity verification")
	}
}

func TestPublicDiscovery(t *testing.T) {
	for _, test := range []struct{ query, kind, id string }{
		{"1forge financial", "openapi", "1forge.com"},
		{"firecrawl_scrape", "mcp", "firecrawl"},
		{"cloudflare-api execute", "mcp", "cloudflare-api"},
		{"source:mcp vercel deployment", "mcp", "vercel-platform"},
		{"source:mcp linear readonly", "mcp", "linear-readonly"},
		{"source:mcp supabase research", "mcp", "supabase-research"},
		{"source:mcp sentry observability", "mcp", "sentry-observability"},
		{"source:mcp notion workspace", "mcp", "notion-workspace"},
		{"source:mcp stripe payments", "mcp", "stripe-payments"},
		{"firecrawl search", "hub", "firecrawl"},
		{"search console", "openapi", "googleapis.com:searchconsole"},
		{"agnes", "community", "agnes-ai"},
	} {
		out, err := Search(test.query)
		if err != nil || len(out.Results) == 0 || out.Results[0].Kind != test.kind || out.Results[0].ID != test.id {
			t.Fatalf("%q: %v %v", test.query, out, err)
		}
	}
	for _, tc := range []struct{ id, name, endpoint, sourceName, sourceURL string }{
		{"cloudflare-api", "Cloudflare API", "https://mcp.cloudflare.com/mcp", "Cloudflare MCP Server", "https://github.com/cloudflare/mcp"},
		{"vercel-platform", "Vercel", "https://mcp.vercel.com", "Vercel MCP documentation", "https://vercel.com/docs/agent-resources/vercel-mcp"},
		{"linear-readonly", "Linear (read-only)", "https://mcp.linear.app/mcp/readonly", "Linear MCP documentation", "https://linear.app/docs/mcp"},
		{"supabase-research", "Supabase (read-only database mode)", "https://mcp.supabase.com/mcp?read_only=true&features=docs,database,debugging,development", "Supabase MCP Server documentation", "https://supabase.com/docs/guides/ai-tools/mcp"},
		{"sentry-observability", "Sentry", "https://mcp.sentry.dev/mcp", "Sentry MCP documentation", "https://docs.sentry.io/product/sentry-mcp/"},
		{"notion-workspace", "Notion", "https://mcp.notion.com/mcp", "Notion MCP documentation", "https://developers.notion.com/guides/mcp/overview"},
		{"stripe-payments", "Stripe (payments; write-capable)", "https://mcp.stripe.com", "Stripe MCP documentation", "https://docs.stripe.com/mcp"},
	} {
		out, err := Search("source:mcp " + tc.id)
		if err != nil || len(out.Results) != 1 {
			t.Fatalf("MCP connector %s missing from discovery: %#v, %v", tc.id, out.Results, err)
		}
		item := out.Results[0]
		if item.Name != tc.name || item.URL != tc.endpoint || item.Trust != "built_in" || item.SourceName != tc.sourceName || item.SourceURL != tc.sourceURL || item.PublicMCP != "" {
			t.Fatalf("MCP connector %s lost endpoint attribution or trust boundary: %+v", tc.id, item)
		}
	}
	firecrawl, err := Search("firecrawl search")
	if err != nil || len(firecrawl.Results) < 2 || firecrawl.Results[0].CatalogID != "hub.firecrawl" || firecrawl.Results[1].CatalogID != "mcp.firecrawl" {
		t.Fatalf("expected source-qualified identities for Firecrawl's hub and MCP entries: %#v, %v", firecrawl.Results, err)
	}
	matched, err := Search("crossref scholarly")
	if err != nil || len(matched.Results) != 1 || matched.Results[0].CatalogID != "scholarly.crossref" || matched.Results[0].Score <= 0 {
		t.Fatalf("expected an exactly matched scholarly catalog result with lexical evidence: %#v, %v", matched.Results, err)
	}
	europePMC, err := Search("europepmc biomedical publications")
	if err != nil || len(europePMC.Results) != 1 || europePMC.Results[0].CatalogID != "scholarly.europepmc" || europePMC.Results[0].URL != "https://dev.europepmc.org/RestfulWebService" || europePMC.Results[0].SourceName != "Europe PMC" || europePMC.Results[0].SourceURL != europePMC.Results[0].URL || europePMC.Results[0].LicenseURL != "" || europePMC.Results[0].RightsNote == "" {
		t.Fatalf("Europe PMC discovery missing attribution: %#v, %v", europePMC, err)
	}
	community, err := Search("source:community")
	if err != nil || len(community.Results) == 0 || community.Results[0].SourceName != "Awesome Free AI APIs by @RitOnchain" || community.Results[0].LicenseURL != "https://creativecommons.org/licenses/by/4.0/" {
		t.Fatalf("community listing provenance is not scoped to the source: %#v, %v", community.Results, err)
	}
	for _, kind := range []string{"hub", "mcp", "oauth", "openapi", "public-apis"} {
		rows, err := Search("source:" + kind)
		if err != nil || len(rows.Results) == 0 {
			t.Fatalf("missing %s provenance records: %v", kind, err)
		}
		for _, item := range rows.Results {
			if item.SourceName == "" || item.SourceURL == "" {
				t.Fatalf("missing per-entry provenance for %s: %+v", kind, item)
			}
		}
	}
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/integrations", nil))
	body := w.Body.String()
	var page response
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != 200 || page.Total <= len(page.Results) || len(page.Results) != integrationPageDefault || page.CommunitySource == "" || page.CommunityLicense != "https://creativecommons.org/licenses/by/4.0/" || strings.Contains(body, `"attribution"`) || strings.Contains(body, `"source":"https://github.com/RitOnchain`) || strings.Contains(body, `"license":"https://creativecommons.org`) || strings.Contains(body, "GSC_TOKEN_FILE") || strings.Contains(body, `"command":`) {
		t.Fatalf("catalog response invalid: decode=%v status=%d total=%d count=%d global attribution=%v global source=%v global license=%v", err, w.Code, page.Total, len(page.Results), strings.Contains(body, `"attribution"`), strings.Contains(body, `"source":"https://github.com/RitOnchain`), strings.Contains(body, `"license":"https://creativecommons.org`))
	}
	communityPage, err := Page("source:community", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	encodedCommunity, _ := json.Marshal(communityPage)
	if !strings.Contains(string(encodedCommunity), "@RitOnchain") || !strings.Contains(string(encodedCommunity), "creativecommons.org/licenses/by/4.0") {
		t.Fatal("community listing lacks scoped attribution and license")
	}
}

func TestManagedResearchConnectorsExposeTheirHealthCapability(t *testing.T) {
	for _, id := range []string{"voyage", "pexels", "unsplash", "deepseek", "xai", "cerebras", "vercel", "supabase", "cloudflare", "sentry", "perplexity", "brave-search-admin", "figma", "railway", "gitlab", "slack"} {
		out, err := Search("source:hub " + id)
		if err != nil || len(out.Results) == 0 {
			t.Fatalf("missing managed connector %s: %v", id, err)
		}
		var found bool
		for _, item := range out.Results {
			if item.ID == id && item.ProviderCheck != "" && item.ProviderCheckDocs != "" && item.Trust == "built_in" && item.SourceName == "Vrooli Integration Hub" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("managed connector %s lost built-in trust/provenance or health capability: %+v", id, out.Results)
		}
	}
}

func TestJinaIsSearchableAsManagedResearchWithoutClaimingHealthVerification(t *testing.T) {
	out, err := Search("source:hub jina")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range out.Results {
		if item.ID == "jina" {
			if item.Trust != "built_in" || item.SourceName != "Vrooli Integration Hub" || !item.BoundSearch || item.ProviderCheck != "" || item.ProviderCheckDocs != "" || item.ProviderCheckNote == "" {
				t.Fatalf("Jina catalog entry has incorrect provenance or an unsupported health claim: %+v", item)
			}
			return
		}
	}
	t.Fatalf("managed Jina connector missing from API Library search: %+v", out.Results)
}

func TestGmailCatalogExplainsOAuthHealthEvidence(t *testing.T) {
	out, err := Search("source:oauth gmail")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range out.Results {
		if item.ID == "gmail" {
			if item.Kind != "oauth" || item.ProviderCheck != "" || !strings.Contains(item.ProviderCheckNote, "authorized bound operation") {
				t.Fatalf("Gmail catalog overstates OAuth health evidence: %+v", item)
			}
			return
		}
	}
	t.Fatalf("Gmail OAuth connector missing from API Library: %+v", out.Results)
}

func TestIntegrationHandlerPagesEveryMatchingSourceResult(t *testing.T) {
	full, err := Search("source:public-apis")
	if err != nil || full.Total <= 4 || full.Total != len(full.Results) {
		t.Fatalf("public source catalog missing: total=%d err=%v", full.Total, err)
	}
	request := func(offset string) response {
		t.Helper()
		w := httptest.NewRecorder()
		Handler(w, httptest.NewRequest("GET", "/integrations?q=source%3Apublic-apis&limit=2&offset="+offset, nil))
		var page response
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatalf("page %s returned %d: %s", offset, w.Code, w.Body.String())
		}
		return page
	}
	first, second := request("0"), request("2")
	if first.Total != full.Total || second.Total != full.Total || first.KindTotals["public-apis"] != full.Total || len(first.Results) != 2 || len(second.Results) != 2 {
		t.Fatalf("page totals or size lost: full=%d first=%+v second=%+v", full.Total, first, second)
	}
	for i, page := range []response{first, second} {
		for j, item := range page.Results {
			if want := full.Results[i*2+j].CatalogID; item.CatalogID != want {
				t.Fatalf("page item %d/%d = %s, want %s", i, j, item.CatalogID, want)
			}
		}
	}

	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/integrations?limit=201", nil))
	if w.Code != 400 {
		t.Fatalf("unbounded page limit returned %d", w.Code)
	}
	w = httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/integrations?offset=10001", nil))
	if w.Code != 400 {
		t.Fatalf("unbounded page offset returned %d", w.Code)
	}
}

func TestBundledSnapshotLoadersRejectInvalidMetadataAndRows(t *testing.T) {
	community := `{"revision":"0123456789012345678901234567890123456789","sha256":"` + strings.Repeat("a", 64) + `","providers":[{"id":"x","name":"X","url":"https://x.example","verified":"2026-12-13","compatible":true,"card":false,"phone":false}]}`
	if _, err := loadCommunitySnapshot([]byte(community)); err != nil {
		t.Fatalf("valid community snapshot rejected: %v", err)
	}
	for _, raw := range []string{
		strings.Replace(community, strings.Repeat("a", 64), "bad", 1),
		strings.Replace(community, `"https://x.example"`, `"javascript:alert(1)"`, 1),
		strings.Replace(community, `{"id":"x","name":"X","url":"https://x.example","verified":"2026-12-13","compatible":true,"card":false,"phone":false}`, `{"id":"x","name":"X","url":"https://x.example","verified":"2026-12-13","compatible":true,"card":false,"phone":false},{"id":"x","name":"X2","url":"https://x2.example","verified":"2026-12-13","compatible":true,"card":false,"phone":false}`, 1),
	} {
		if _, err := loadCommunitySnapshot([]byte(raw)); err == nil {
			t.Errorf("accepted invalid community snapshot: %s", raw)
		}
	}

	openapi := `{"sha256":"` + strings.Repeat("b", 64) + `","providers":[{"id":"example","name":"Example API","url":"https://api.apis.guru/v2/specs/example.com/1/openapi.json"}]}`
	if _, err := loadOpenAPISnapshot([]byte(openapi)); err != nil {
		t.Fatalf("valid OpenAPI snapshot rejected: %v", err)
	}
	if _, err := loadOpenAPISnapshot([]byte(strings.Replace(openapi, "api.apis.guru", "other.example", 1))); err == nil {
		t.Fatal("accepted OpenAPI URL outside the attributed source")
	}

	publicAPIs := `{"revision":"0123456789012345678901234567890123456789","sha256":"` + strings.Repeat("c", 64) + `","entries":1,"providers":[{"id":"api","name":"API","url":"https://api.example","category":"Research","record":"README.md#L1"}]}`
	if _, err := loadPublicAPISnapshot([]byte(publicAPIs)); err != nil {
		t.Fatalf("valid Public APIs snapshot rejected: %v", err)
	}
	if _, err := loadPublicAPISnapshot([]byte(strings.Replace(publicAPIs, `"entries":1`, `"entries":2`, 1))); err == nil {
		t.Fatal("accepted Public APIs entry count mismatch")
	}
}

func TestExternalSourcesCannotAuthorizeSetup(t *testing.T) {
	directory, err := Search("")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range directory.Results {
		switch e.Kind {
		case "openapi", "community", "public-apis", "awesome-mcp":
			invalidURL := e.URL != "" && !strings.HasPrefix(e.URL, "https://")
			missingURL := e.URL == "" && e.Kind != "public-apis"
			if e.PublicMCP != "" || e.Scholarly != "" || e.BoundSearch || e.Trust != "unreviewed" || e.KeyPage != "" || e.ProviderCheck != "" || e.Scope != "" || len(e.Tools) > 0 || invalidURL || missingURL {
				t.Fatalf("external row crossed trust boundary: %q", e.ID)
			}
		case "oauth", "hub", "mcp", "scholarly":
			if e.Trust != "built_in" {
				t.Fatalf("unexpected trust for %q", e.ID)
			}
		default:
			t.Fatalf("unknown source %s", e.Kind)
		}
	}
}

func TestTrustClassificationFailsClosedForUnknownSourceKind(t *testing.T) {
	if trust, ok := trustForKind("future-source"); ok || trust != "" {
		t.Fatalf("unknown source kind received trust %q", trust)
	}
	if err := prepareEntries([]entry{{ID: "unreviewed", Kind: "future-source"}}); err == nil {
		t.Fatal("unknown source kind was silently admitted into the searchable directory")
	}
	for _, kind := range []string{"hub", "mcp", "oauth", "scholarly"} {
		if trust, ok := trustForKind(kind); !ok || trust != "built_in" {
			t.Errorf("%s trust = %q, %t; want built_in", kind, trust, ok)
		}
	}
	for _, kind := range []string{"community", "openapi", "public-apis", "awesome-mcp"} {
		if trust, ok := trustForKind(kind); !ok || trust != "unreviewed" {
			t.Errorf("%s trust = %q, %t; want unreviewed", kind, trust, ok)
		}
	}
}

func TestAwesomeMCPSnapshotCarriesPinnedAttributionAndNonExecutableTrust(t *testing.T) {
	result, err := Search("source:awesome-mcp firecrawl-firecrawl-mcp-server")
	if err != nil || len(result.Results) != 1 {
		t.Fatalf("Awesome MCP source query failed: %#v %v", result.Results, err)
	}
	item := result.Results[0]
	if item.Trust != "unreviewed" || item.Kind != "awesome-mcp" || item.URL != "https://github.com/firecrawl/firecrawl-mcp-server" ||
		!strings.Contains(item.SourceURL, "3fa8c2a8c324d31644b4e1143626894fe60b0089/README.md#L") ||
		!strings.Contains(item.LicenseURL, "3fa8c2a8c324d31644b4e1143626894fe60b0089/LICENSE") ||
		item.SourceName != "Awesome MCP Servers by punkpeye" || item.ProviderCheck != "" || len(item.Tools) != 0 || item.PublicMCP != "" {
		t.Fatalf("snapshot lost pinned attribution or crossed into executable trust: %+v", item)
	}
	if _, err := loadAwesomeMCPSnapshot([]byte(`{"revision":"0000000000000000000000000000000000000000","sha256":"` + strings.Repeat("a", 64) + `","entries":1,"providers":[{"id":"x","name":"x","url":"https://github.com/owner/repo","category":"x","record":"README.md#L1"},{"id":"x","name":"x","url":"https://github.com/owner/repo","category":"x","record":"README.md#L2"}]}`)); err == nil {
		t.Fatal("duplicate repository listings were accepted")
	}
}

func TestConnectedSearchCatalog(t *testing.T) {
	results, err := Search("web-search connected")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"firecrawl": true, "exa": true, "tavily": true, "brave-search": true, "perplexity": true, "semantic-scholar": true, "pexels": true, "unsplash": true, "jina": true}
	for _, e := range results.Results {
		if !e.BoundSearch {
			continue
		}
		if e.Kind != "hub" || !want[e.ID] {
			t.Fatalf("incorrect managed search provider %q", e.ID)
		}
		delete(want, e.ID)
	}
	if len(want) > 0 {
		t.Fatalf("missing providers %v", want)
	}
}

func TestPublicToolDiscovery(t *testing.T) {
	c, err := Search("keyless mcp call")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range c.Results {
		if e.PublicMCP == "" {
			continue
		}
		if e.Kind != "mcp" || e.ID == "gsc" || !strings.HasPrefix(e.PublicMCP, "https://") {
			t.Fatal("invalid public destination", e.ID)
		}
		count += len(e.Tools)
	}
	if count != 30 {
		t.Fatalf("expected 30 built-in tools, got %d", count)
	}
}

func TestSearchClassification(t *testing.T) {
	for _, tc := range []struct{ query, kind string }{
		{"firecrawl TRUST:Built-in source:mcp", "mcp"},
		{"trust:built_in source:hub firecrawl", "hub"},
		{"trust:unreviewed source:community", "community"},
		{"source:openapi financial", "openapi"},
		{"trust:unreviewed source:hub", ""},
		{"source:mcp source:openapi", ""},
		{"trust:built-in trust:unreviewed", ""},
		{"trust:", ""},
		{"source:invalid", ""},
	} {
		out, err := Search(tc.query)
		if err != nil || (len(out.Results) == 0) != (tc.kind == "") || len(out.CommunityHash) != 64 || len(out.OpenAPIHash) != 64 {
			t.Fatalf("unexpected result for %q: %d matches, %v", tc.query, len(out.Results), err)
		}
		for _, item := range out.Results {
			if item.Kind != tc.kind {
				t.Fatalf("%q matched %q", tc.query, item.Kind)
			}
		}
	}
}

func TestSearchTotalSurvivesLimitedPreview(t *testing.T) {
	out, err := Search("source:scholarly")
	if err != nil || out.Total != len(out.Results) || out.Total < 2 {
		t.Fatal("missing full count", err, out.Total)
	}
	preview, err := Preview("source:scholarly", 1)
	if err != nil || preview.Total != out.Total || len(preview.Results) != 1 || preview.Results[0].ID != out.Results[0].ID {
		t.Fatal("preview lost total")
	}
	empty, err := Search("source:community trust:built-in")
	if err != nil || empty.Total != 0 {
		t.Fatal("incorrect empty count", err, empty.Total)
	}
}

func TestFindSpecificTools(t *testing.T) {
	for query, want := range map[string]string{
		"source:mcp markdown":     "firecrawl_scrape",
		"tool:pdf":                "firecrawl_parse",
		"tool:* GitHub question":  "ask_wiki_question",
		"tool:query-docs":         "query-docs",
		"tool:sitemaps":           "list_sitemaps",
		"tool:* scrape pdf":       "",
		"tool:* trust:unreviewed": "",
		"tool:* source:hub":       "",
		"tool:":                   "",
	} {
		out, err := Search(query)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" {
			if out.Total != 0 {
				t.Errorf("unexpected matches for %s", query)
			}
			continue
		}
		if query == "source:mcp markdown" || query == "tool:pdf" {
			if out.Total != 2 {
				t.Errorf("expected both Firecrawl servers for %s, got %d", query, out.Total)
			}
			for _, item := range out.Results {
				found := false
				for _, tool := range item.ToolMatches {
					if tool.Name == want {
						found = true
					}
				}
				if !found || item.ID == "firecrawl-oauth" && (len(item.AgentTools) != 10 || item.PublicMCP != "") {
					t.Errorf("invalid tool match for %s", item.ID)
				}
			}
			continue
		}
		if out.Total != 1 || len(out.Results[0].ToolMatches) != 1 || out.Results[0].ToolMatches[0].Name != want {
			t.Errorf("%q did not isolate %s", query, want)
		}
	}
	out, err := Search("tool:*")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range out.Results {
		if e.Kind != "mcp" || len(e.Tools) != len(e.ToolMatches) {
			t.Fatal(e.ID)
		}
		n += len(e.ToolMatches)
	}
	if n != 99 {
		t.Fatal(n)
	}
}

func TestCommunityFacts(t *testing.T) {
	for query, want := range map[string]int{
		"card:no": 82, "card:yes": 7, "phone:no": 76, "phone:yes": 13,
		"offer:permanent": 32, "offer:renewable": 29, "offer:trial": 28,
		"warning:logs-prompts": 1, "warning:any": 25, "warning:logs": 0,
		"offer:permanent compatible:OpenAI card:no phone:no": 25,
		"source:hub card:no": 0, "phone:yes phone:no": 0, "card:unknown": 0, "warning:": 0,
		"source:openapi compatible:openai": 0, "trust:built-in offer:trial": 0,
	} {
		out, err := Preview(query, 3)
		if err != nil || out.Total != want || len(out.Results) != min(want, 3) {
			t.Errorf("%s: got %d, want %d (%v)", query, out.Total, want, err)
		}
		for _, e := range out.Results {
			if e.Kind != "community" || e.Trust != "unreviewed" || e.Card == nil || e.Phone == nil || e.SourceChecked == "" || !strings.Contains(e.Description, e.SourceChecked) {
				t.Fatalf("missing reported facts for %s", e.ID)
			}
		}
	}
}

func TestReviewedKeyPage(t *testing.T) {
	out, err := Search("source:hub firecrawl")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range out.Results {
		if item.ID == "firecrawl" && item.Trust == "built_in" && item.KeyPage == "https://www.firecrawl.dev/app/api-keys" {
			return
		}
	}
	t.Fatal("missing Firecrawl key page")
}

func TestProviderSetupFilters(t *testing.T) {
	for query, want := range map[string]int{"provider:Firecrawl": 4, "provider:firecrawl access:oauth": 1, "provider:firecrawl access:public": 2, "provider:firecrawl access:key": 1, "provider:firecrawl source:community": 0, "provider:firecrawl source:mcp tool:firecrawl_search access:oauth": 1, "access:host trust:unreviewed": 0, "provider:grep-app": 1} {
		page, err := Search(query)
		if err != nil || page.Total != want {
			t.Errorf("%s matched %d, want %d, error %v", query, page.Total, want, err)
		}
		for _, row := range page.Results {
			if row.Trust != "built_in" || row.ProviderID == "" || row.AccessMode == "" {
				t.Errorf("missing setup metadata for %s", row.ID)
			}
		}
	}
}
