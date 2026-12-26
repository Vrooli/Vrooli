// Package keycatalog describes Integration Hub's supported single-key lifecycle.
// Scopes describe binding intent. They do not prove upstream permissions.
package keycatalog

// Only explicit setup destinations can be opened or sent in a login notification.
// General provider URLs and externally indexed directory entries are never promoted.
var keyPages = map[string]string{
	"browserbase":  "https://www.browserbase.com/settings",
	"exa":          "https://dashboard.exa.ai/api-keys",
	"tavily":       "https://app.tavily.com/home",
	"serpapi":      "https://serpapi.com/manage-api-key",
	"anthropic":    "https://platform.claude.com/keys/api-keys",
	"mistral":      "https://console.mistral.ai/api-keys",
	"cohere":       "https://dashboard.cohere.com/api-keys",
	"voyage":       "https://dashboard.voyageai.com/api-keys",
	"replicate":    "https://replicate.com/account/api-tokens",
	"elevenlabs":   "https://elevenlabs.io/app/developers/api-keys",
	"stripe":       "https://dashboard.stripe.com/apikeys",
	"huggingface":  "https://huggingface.co/settings/tokens",
	"deepseek":     "https://platform.deepseek.com/api_keys",
	"vercel":       "https://vercel.com/account/tokens",
	"supabase":     "https://supabase.com/dashboard/account/tokens",
	"cloudflare":   "https://dash.cloudflare.com/profile/api-tokens",
	"linear":       "https://linear.app/settings/account/security",
	"notion":       "https://www.notion.so/my-integrations",
	"resend":       "https://resend.com/api-keys",
	"brave-search": "https://api-dashboard.search.brave.com/app/keys",
	"unsplash":     "https://unsplash.com/oauth/applications",
	"gitlab":       "https://gitlab.com/-/user_settings/personal_access_tokens",
	"sentry":       "https://sentry.io/settings/account/api/auth-tokens/",
	"firecrawl":    "https://www.firecrawl.dev/app/api-keys",
	"openrouter":   "https://openrouter.ai/settings/keys",
	"groq":         "https://console.groq.com/keys",
	"openai":       "https://platform.openai.com/api-keys",
	"gemini":       "https://aistudio.google.com/apikey",
	"github":       "https://github.com/settings/personal-access-tokens/new",
	"jina":         "https://jina.ai/api-dashboard/key-manager",
}

type Connector struct {
	KeyPage           string `json:"key_page,omitempty"`
	ID                string `json:"id"`
	Name              string `json:"name"`
	Scope             string `json:"scope"`
	Purpose           string `json:"purpose"`
	URL               string `json:"url"`
	ProviderCheck     string `json:"provider_check,omitempty"`
	ProviderCheckDocs string `json:"provider_check_docs,omitempty"`
	ProviderCheckNote string `json:"provider_check_note,omitempty"`
}

// All returns a fresh list. External discovery sources cannot register keys.
func All() []Connector {
	entry := func(id, name, scope, purpose, url string) Connector {
		connector := Connector{KeyPage: keyPages[id], ID: id, Name: name, Scope: scope, Purpose: purpose, URL: url}
		if check, ok := CheckFor(id); ok {
			connector.ProviderCheck = check.URL
			connector.ProviderCheckDocs = check.DocsURL
		} else {
			switch id {
			case "browserbase":
				connector.ProviderCheckNote = "Test your project in Device Control settings without starting a paid session."
			case "brave-search":
				connector.ProviderCheckNote = "Verification requires a search request, which can consume plan credits."
			case "exa":
				connector.ProviderCheckNote = "Verification requires a search request; Exa has no separate credential metadata endpoint."
			case "fred":
				connector.ProviderCheckNote = "FRED requires the key in a query parameter and has no credential metadata endpoint."
			case "jina":
				connector.ProviderCheckNote = "The public model-list endpoint does not verify credentials."
			case "semantic-scholar":
				connector.ProviderCheckNote = "No account metadata endpoint is documented; verification would send a paper search and consume rate limit."
			case "posthog":
				connector.ProviderCheckNote = "The API host varies by region; this connection does not store its region."
			case "resend":
				connector.ProviderCheckNote = "Restricted sending-only keys prevent a generic metadata check."
			case "serpapi":
				connector.ProviderCheckNote = "The account check requires a query-string key, which the Hub does not send."
			case "pexels":
				connector.ProviderCheckNote = "Verification requires a curated-photo read; no separate credential metadata endpoint is documented."
			case "unsplash":
				connector.ProviderCheckNote = "Verification requires a photo-list read; no separate credential metadata endpoint is documented."
			case "voyage":
				connector.ProviderCheckNote = "Verification requires a file-list read; no account metadata endpoint is documented."
			}
		}
		return connector
	}
	return []Connector{
		entry("openrouter", "OpenRouter", "models", "Use configured OpenRouter models", "https://openrouter.ai/keys"),
		entry("github", "GitHub", "repository-read", "Read approved portfolio repositories, issues and pull requests", "https://github.com/settings/personal-access-tokens/new"),
		entry("gitlab", "GitLab.com", "repository-read", "Read approved portfolio repositories, issues and merge requests", "https://docs.gitlab.com/user/profile/personal_access_tokens/"),
		entry("browserbase", "Browserbase", "browser-sessions", "Time-limited hosted browser sessions in Device Control", "https://www.browserbase.com/"),
		entry("firecrawl", "Firecrawl", "search", "Web search, scraping and research with web-search", "https://www.firecrawl.dev/"),
		entry("jina", "Jina AI", "search", "Web search, page reading, embeddings and reranking for research", "https://jina.ai/api-dashboard/key-manager"),
		entry("exa", "Exa", "search", "Semantic web search and research with web-search", "https://exa.ai/"),
		entry("tavily", "Tavily", "search", "Research and web search", "https://www.tavily.com/"),
		entry("brave-search", "Brave Search", "search", "Web and news search", "https://brave.com/search/api/"),
		entry("brave-search-admin", "Brave Search Admin", "search-admin", "Read Brave API key and organization status using a separately scoped admin key", "https://api-dashboard.search.brave.com/documentation/guides/admin-api"),
		entry("serpapi", "SerpApi", "search", "Search results and market research", "https://serpapi.com/"),
		entry("perplexity", "Perplexity", "search", "Research with cited answers", "https://www.perplexity.ai/"),
		entry("openai", "OpenAI", "models", "Text, image, speech and embeddings", "https://platform.openai.com/"),
		entry("anthropic", "Anthropic", "models", "Claude text and code generation", "https://www.anthropic.com/"),
		entry("gemini", "Google Gemini", "models", "Multimodal analysis and generation", "https://ai.google.dev/"),
		entry("groq", "Groq", "models", "Language model inference", "https://console.groq.com/"),
		entry("mistral", "Mistral", "models", "Text generation and document OCR", "https://mistral.ai/"),
		entry("cohere", "Cohere", "models", "Embeddings and reranking", "https://cohere.com/"),
		entry("voyage", "Voyage AI", "models", "Embeddings and reranking", "https://www.voyageai.com/"),
		entry("replicate", "Replicate", "models", "Image and video generation", "https://replicate.com/"),
		entry("elevenlabs", "ElevenLabs", "speech", "Voice and speech synthesis", "https://elevenlabs.io/"),
		entry("deepgram", "Deepgram", "speech", "Speech transcription", "https://deepgram.com/"),
		entry("semantic-scholar", "Semantic Scholar", "papers", "Academic papers and citation research", "https://www.semanticscholar.org/product/api"),
		entry("openalex", "OpenAlex", "papers", "Scholarly research and citations", "https://openalex.org/"),
		entry("fred", "FRED", "series", "Economic time series research", "https://fred.stlouisfed.org/"),
		entry("pexels", "Pexels", "media", "Stock photo and video search", "https://www.pexels.com/api/"),
		entry("unsplash", "Unsplash", "media", "Portfolio photography search", "https://unsplash.com/developers"),
		entry("stripe", "Stripe", "payments", "Payment processing, subscriptions and billing", "https://dashboard.stripe.com/apikeys"),
		entry("huggingface", "Hugging Face", "models", "Open model and dataset discovery, inference and Spaces", "https://huggingface.co/settings/tokens"),
		entry("deepseek", "DeepSeek", "models", "OpenAI-compatible model inference and built-in web research tools", "https://platform.deepseek.com/api_keys"),
		entry("xai", "xAI", "models", "Grok models, image understanding, and agentic APIs", "https://console.x.ai/"),
		entry("cerebras", "Cerebras", "models", "High-throughput model inference", "https://cloud.cerebras.ai/platform"),
		entry("vercel", "Vercel", "deployments", "Portfolio project deployments, domains and hosting metadata", "https://vercel.com/account/settings/tokens"),
		entry("supabase", "Supabase", "database", "Portfolio project and backend management metadata", "https://supabase.com/dashboard/account/tokens"),
		entry("cloudflare", "Cloudflare", "network", "DNS, edge, worker and network configuration", "https://dash.cloudflare.com/profile/api-tokens"),
		entry("sentry", "Sentry", "observability", "Application errors, performance and project monitoring", "https://sentry.io/settings/account/api/auth-tokens/"),
		entry("linear", "Linear", "project-management", "Portfolio issues, projects, teams and product planning", "https://linear.app/settings/api"),
		entry("slack", "Slack", "team-communication", "Read approved workspace context and coordinate portfolio work", "https://api.slack.com/apps"),
		entry("figma", "Figma", "design", "Read authorized design files and account metadata for portfolio UI work", "https://developers.figma.com/docs/rest-api/personal-access-tokens/"),
		entry("railway", "Railway", "deployments", "Inspect portfolio project and deployment metadata with an account token", "https://docs.railway.com/integrations/api"),
		entry("notion", "Notion", "knowledge", "Portfolio documentation, research notes and workspace search", "https://www.notion.so/profile/integrations"),
		entry("posthog", "PostHog", "analytics", "Portfolio product analytics, feature flags and session insights", "https://us.posthog.com/settings/user-api-keys"),
		entry("resend", "Resend", "email", "Transactional email delivery and deliverability metadata", "https://resend.com/api-keys"),
	}
}

func Lookup(id string) (Connector, bool) {
	for _, c := range All() {
		if c.ID == id {
			return c, true
		}
	}
	return Connector{}, false
}
