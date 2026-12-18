package discovery

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicDiscovery(t *testing.T) {
	for _, test := range []struct{ query, kind, id string }{
		{"1forge financial", "openapi", "1forge.com"},
		{"firecrawl_scrape", "mcp", "firecrawl"},
		{"firecrawl search", "hub", "firecrawl"},
		{"search console", "mcp", "gsc"},
		{"agnes", "community", "agnes-ai"},
	} {
		out, err := Search(test.query)
		if err != nil || len(out.Results) == 0 || out.Results[0].Kind != test.kind || out.Results[0].ID != test.id {
			t.Fatalf("%q: %v %v", test.query, out, err)
		}
	}
	firecrawl, err := Search("firecrawl search")
	if err != nil || len(firecrawl.Results) < 2 || firecrawl.Results[0].CatalogID != "hub.firecrawl" || firecrawl.Results[1].CatalogID != "mcp.firecrawl" {
		t.Fatalf("expected source-qualified identities for Firecrawl's hub and MCP entries: %#v, %v", firecrawl.Results, err)
	}
	matched, err := Search("crossref scholarly")
	if err != nil || len(matched.Results) != 1 || matched.Results[0].CatalogID != "scholarly.crossref" || matched.Results[0].Score != 1 {
		t.Fatalf("expected an exactly matched scholarly catalog result with binary lexical score: %#v, %v", matched.Results, err)
	}
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/integrations", nil))
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "@RitOnchain") || !strings.Contains(body, "creativecommons.org") || !strings.Contains(body, "logs-prompts") || strings.Contains(body, "GSC_TOKEN_FILE") || strings.Contains(body, `"command":`) {
		t.Fatal("unsafe or unattributed catalog")
	}
}

func TestExternalSourcesCannotAuthorizeSetup(t *testing.T) {
	directory, err := Search("")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range directory.Results {
		switch e.Kind {
		case "openapi", "community":
			if e.PublicMCP != "" || e.Scholarly != "" || e.BoundSearch || e.Trust != "unreviewed" || e.ProviderCheck != "" || e.Scope != "" || len(e.Tools) > 0 || !strings.HasPrefix(e.URL, "https://") {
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

func TestConnectedSearchCatalog(t *testing.T) {
	results, err := Search("web-search connected")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"firecrawl": true, "exa": true, "tavily": true, "brave-search": true, "perplexity": true, "semantic-scholar": true, "pexels": true, "unsplash": true}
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
	if count != 23 {
		t.Fatalf("expected 23 built-in tools, got %d", count)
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
	if n != 41 {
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
