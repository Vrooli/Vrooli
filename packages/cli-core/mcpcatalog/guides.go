package mcpcatalog

import "strings"

// ToolGuide is locally written discovery metadata, independent of protocol
// receipts. It never changes a definition digest or grants permission to call.
type ToolGuide struct {
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
}

// Keep untrusted remote descriptions, installation commands, and schema text
// out of offline search. TestToolGuideCoverage checks both directions.
var purposes = map[string]map[string]string{
	"vrooli-hub": {
		"hub_find":    "Search reviewed public MCP tools and their local health.",
		"hub_prepare": "Fetch a single live schema and fingerprint without invoking a tool.",
		"hub_call":    "Call one reviewed public route with a matching schema fingerprint.",
	},
	"firecrawl-oauth": {
		"alexandria_library_read":           "Read structured data from an Alexandria provider.",
		"alexandria_library_search":         "Find Alexandria data sources and provider capabilities.",
		"firecrawl_agent":                   "Run structured web research with an agent.",
		"firecrawl_agent_activity":          "Read a research agent's live activity.",
		"firecrawl_agent_status":            "Check research agent progress and retrieve results.",
		"firecrawl_check_crawl_status":      "Check crawl progress and retrieve available results.",
		"firecrawl_crawl":                   "Start a multi-page website crawl.",
		"firecrawl_credit_usage":            "Check team credit balance and usage.",
		"firecrawl_developer_search":        "Search public code repositories, GitHub issues and pull requests.",
		"firecrawl_feedback":                "Send feedback about Firecrawl results.",
		"firecrawl_gov_search":              "Search US federal, state and local laws and regulations.",
		"firecrawl_interact":                "Control a live browser session.",
		"firecrawl_interact_stop":           "Stop a live browser session.",
		"firecrawl_job_cancel":              "Cancel queued job operations.",
		"firecrawl_job_create":              "Create a job to group batch operations.",
		"firecrawl_job_export":              "Export batch results as Markdown or JSON.",
		"firecrawl_job_run":                 "Queue batch searches and scrapes.",
		"firecrawl_job_status":              "Inspect job progress and operation counts.",
		"firecrawl_map":                     "Map indexed URLs on one website.",
		"firecrawl_monitor_check":           "Read page results for a single monitor check.",
		"firecrawl_monitor_checks":          "List a monitor's historical checks.",
		"firecrawl_monitor_create":          "Schedule recurring scrape, crawl or search checks.",
		"firecrawl_monitor_delete":          "Delete a monitor and stop scheduled checks.",
		"firecrawl_monitor_get":             "Read one monitor's settings and status.",
		"firecrawl_monitor_list":            "List the account's scheduled monitors.",
		"firecrawl_monitor_run":             "Trigger an immediate monitor check.",
		"firecrawl_monitor_update":          "Change settings for future monitor checks.",
		"firecrawl_parse":                   "Parse a PDF or document into text, links or a summary.",
		"firecrawl_provider_directory":      "Browse the Alexandria provider directory by category.",
		"firecrawl_recommended_providers":   "List suggested data providers for the team.",
		"firecrawl_research_inspect_paper":  "Look up publication metadata by paper identifier.",
		"firecrawl_research_lookup_protein": "Look up a reviewed UniProt protein record.",
		"firecrawl_research_read_paper":     "Find relevant passages in a research paper.",
		"firecrawl_research_related_papers": "Find related papers through citations.",
		"firecrawl_research_search_papers":  "Search academic papers by metadata and abstract.",
		"firecrawl_save_skill":              "Create or edit a team skill.",
		"firecrawl_scrape":                  "Extract a web page as Markdown, links, HTML or screenshots.",
		"firecrawl_search":                  "Search the web for current information.",
		"firecrawl_search_feedback":         "Report incorrect web search results.",
		"firecrawl_usage_dashboard":         "Open the account dashboard for usage and data providers.",
		"jobs_search":                       "Find job postings and check availability.",
		"people_company_enrich":             "Enrich a known person or company profile.",
		"people_company_search":             "Find people or companies by filters.",
		"shopping_search":                   "Find products and compare prices across stores.",
	},
	"firecrawl": {
		"firecrawl_scrape": "Scrape a web page and extract its content as Markdown.",
		"firecrawl_parse":  "Parse an uploaded document or PDF into text.",
		"firecrawl_search": "Search the web for pages matching a query.",
	},
	"exa": {
		"web_fetch_exa":  "Fetch the text of a web page by URL.",
		"web_search_exa": "Search the web for relevant sources and code research.",
	},
	"context7": {
		"resolve-library-id": "Find a software library ID by package name.",
		"query-docs":         "Look up library documentation and code examples by library ID.",
	},
	"grep-app":        {"searchGitHub": "Find literal code patterns and implementation examples across public GitHub repositories."},
	"cloudflare-docs": {"search_cloudflare_documentation": "Search the Cloudflare developer documentation for DNS, networking, Workers and deployment guidance.", "migrate_pages_to_workers_guide": "Read the Cloudflare Pages to Workers migration guide."},
	"huggingface-hub": {"hub_repo_details": "Get metadata about public Hugging Face models, datasets and Spaces by repository ID."},
	"langchain-docs":  {"search_docs_by_lang_chain": "Search LangChain documentation for API usage, integration examples and configuration."},
	"firecrawl-docs":  {"search_firecrawl_docs": "Search Firecrawl documentation for API usage, integration examples and configuration."},
	"tavily-docs":     {"search_tavily_docs": "Search Tavily documentation for API usage, integration examples and configuration."},
	"deepwiki": {
		"ask_wiki_question":   "Ask a question about a public GitHub repository and its code.",
		"read_wiki_contents":  "Read the project wiki for a public GitHub repository.",
		"read_wiki_structure": "List documentation topics for a public GitHub repository.",
	},
	"microsoft-learn": {
		"microsoft_code_sample_search": "Search Microsoft Learn for code examples and samples.",
		"microsoft_docs_fetch":         "Fetch a Microsoft Learn documentation page by URL.",
		"microsoft_docs_search":        "Search Microsoft Learn documentation by topic.",
	},
	"openai-docs": {
		"fetch_openai_doc":   "Fetch an OpenAI developer documentation page by URL.",
		"get_openapi_spec":   "Read the OpenAPI specification for an OpenAI API endpoint.",
		"list_api_endpoints": "List OpenAI API endpoints.",
		"list_openai_docs":   "Browse the OpenAI developer documentation index.",
		"search_openai_docs": "Search OpenAI developer documentation by topic.",
	},
	"aws-knowledge": {
		"aws___get_regional_availability": "Check AWS service availability in a region.",
		"aws___list_regions":              "List AWS regions.",
		"aws___read_documentation":        "Read an AWS documentation page by URL.",
		"aws___retrieve_skill":            "Retrieve an AWS skill by name.",
		"aws___search_documentation":      "Search AWS documentation by topic.",
	},
	"cloudflare-api": {
		"docs":    "Search Cloudflare developer documentation.",
		"search":  "Find Cloudflare API endpoints by inspecting the published API specification.",
		"execute": "Execute a Cloudflare API operation using the permissions granted to this connection; operations may change account resources.",
		"whoami":  "Identify the Cloudflare user or account authenticated to this connection.",
	},
	"gsc": {
		"audit_indexing":              "Audit Google indexing for pages on a Search Console property.",
		"batch_inspect_urls":          "Inspect the indexing status of multiple URLs in Google Search Console.",
		"compare_periods":             "Compare Google Search performance between two date ranges.",
		"explain_change":              "Investigate changes in Google Search traffic.",
		"get_site":                    "Read details of one Google Search Console property.",
		"get_sitemap":                 "Read one submitted sitemap in Google Search Console.",
		"inspect_url":                 "Inspect the Google indexing status of one URL.",
		"list_search_appearances":     "List search appearance types for a Google Search Console property.",
		"list_sitemaps":               "List sitemaps submitted to Google Search Console.",
		"list_sites":                  "List sites and properties available in Google Search Console.",
		"query_discover_analytics":    "Analyze traffic from Google Discover.",
		"query_google_news_analytics": "Analyze traffic from Google News.",
		"query_hourly_analytics":      "Analyze Google Search performance by hour.",
		"query_image_analytics":       "Analyze traffic from Google Image Search.",
		"query_news_tab_analytics":    "Analyze traffic from the Google Search News tab.",
		"query_search_analytics":      "Analyze Google Search queries, clicks, impressions and rankings.",
		"query_search_appearance":     "Analyze Google Search performance by search appearance.",
		"query_video_analytics":       "Analyze traffic from Google Video Search.",
	},
	"github":               {},
	"vercel-platform":      {},
	"linear-readonly":      {},
	"supabase-research":    {},
	"sentry-observability": {},
	"notion-workspace":     {},
	"stripe-payments":      {},
}

// ToolGuides includes only unchanged built-ins. A local override cannot
// inherit trust by reusing a server ID or a tool name.
func (c Catalog) ToolGuides() (map[string][]ToolGuide, error) {
	builtin, err := Load("")
	if err != nil {
		return nil, err
	}
	out := make(map[string][]ToolGuide, len(builtin.Servers))
	for _, s := range builtin.Servers {
		out[s.ID] = nil
		current, ok := c.Lookup(s.ID)
		if !ok || !equalExceptEnabled(current, s) {
			continue
		}
		for _, name := range s.ExpectedTools {
			if purpose := purposes[s.ID][name]; purpose != "" {
				out[s.ID] = append(out[s.ID], ToolGuide{Name: name, Purpose: purpose})
			}
		}
	}
	return out, nil
}

// MatchTools requires all words to describe a single tool. For example,
// "scrape pdf" must not join Firecrawl's scrape and parse capabilities.
func MatchTools(server string, guides []ToolGuide, terms []string) []ToolGuide {
	var matches []ToolGuide
tools:
	for _, g := range guides {
		text := strings.ToLower(server + " " + g.Name + " " + g.Purpose)
		for _, term := range terms {
			if !strings.Contains(text, strings.ToLower(term)) {
				continue tools
			}
		}
		matches = append(matches, g)
	}
	return matches
}
