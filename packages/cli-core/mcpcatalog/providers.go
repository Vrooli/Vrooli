package mcpcatalog

// Explicit associations only. A provider match never grants access, transfers a
// credential between transports or changes the exact --connector selector.
func ProviderServers() map[string][]string {
	return map[string][]string{
		"integration-hub": {"vrooli-hub"},
		"firecrawl":       {"firecrawl", "firecrawl-oauth", "firecrawl-docs"},
		"exa":             {"exa"}, "github": {"github"}, "openai": {"openai-docs"},
		"cloudflare": {"cloudflare-api", "cloudflare-docs"}, "vercel": {"vercel-platform"},
		"linear": {"linear-readonly"}, "supabase": {"supabase-research"},
		"sentry": {"sentry-observability"}, "notion": {"notion-workspace"},
		"huggingface": {"huggingface-hub"}, "tavily": {"tavily-docs"},
		"gsc": {"gsc"}, "microsoft-learn": {"microsoft-learn"}, "grep-app": {"grep-app"},
		"langchain": {"langchain-docs"}, "deepwiki": {"deepwiki"}, "context7": {"context7"}, "aws": {"aws-knowledge"},
		"stripe": {"stripe-payments"},
	}

}

// ProviderRoute returns a stable provider and setup mode for a built-in server.
// It describes the reviewed catalog, never the current user's credentials.
func (s Server) ProviderRoute() (string, string) {
	for provider, ids := range ProviderServers() {
		for _, id := range ids {
			if id != s.ID {
				continue
			}
			switch {
			case s.ReviewedPublic() || s.ReviewedHub():
				return provider, "public"
			case s.ReviewedAccount():
				return provider, "oauth"
			default:
				return provider, "host"
			}
		}
	}
	return "", ""
}
