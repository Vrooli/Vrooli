package keycatalog

import "maps"

type AuthStyle string

const (
	AuthHeader AuthStyle = ""
	AuthBasic  AuthStyle = "basic"
)

type ResponseState string

const (
	ResponseObjectList      ResponseState = ""
	ResponseAccountName     ResponseState = "account_name"
	ResponseObject          ResponseState = "object"
	ResponseFirecrawlCredit ResponseState = "firecrawl_credit"
	ResponseOpenRouter      ResponseState = "openrouter_credit"
	ResponseTavily          ResponseState = "tavily_usage"
	ResponseCloudflareToken ResponseState = "cloudflare_token"
	ResponseBraveAdmin      ResponseState = "brave_admin_key"
	ResponseLinearViewer    ResponseState = "linear_viewer"
	ResponseSlackAuth       ResponseState = "slack_auth"
)

// Verification is a reviewed metadata read. Only built-in providers have
// destinations. Never derive one from a connection, search result or overlay.
type Verification struct {
	Method     string
	Body       string
	URL        string
	DocsURL    string
	AuthStyle  AuthStyle
	Header     string
	Prefix     string
	Headers    map[string]string
	Field      string
	ErrorField string
	State      ResponseState
}

// Checks use account metadata or model availability without submitting
// search queries, creating generations, or putting keys in URLs.
var checks = map[string]Verification{
	"github":             {URL: "https://api.github.com/user", DocsURL: "https://docs.github.com/en/rest/users/users#get-the-authenticated-user", Header: "Authorization", Prefix: "Bearer ", Field: "login", Headers: map[string]string{"X-GitHub-Api-Version": "2026-03-10"}, State: ResponseAccountName},
	"gitlab":             {URL: "https://gitlab.com/api/v4/user", DocsURL: "https://docs.gitlab.com/api/users/#retrieve-the-current-user", Header: "PRIVATE-TOKEN", Field: "username", State: ResponseAccountName},
	"firecrawl":          {URL: "https://api.firecrawl.dev/v2/team/credit-usage", DocsURL: "https://docs.firecrawl.dev/api-reference/endpoint/credit-usage", Header: "Authorization", Prefix: "Bearer ", Field: "data", State: ResponseFirecrawlCredit},
	"openrouter":         {URL: "https://openrouter.ai/api/v1/key", DocsURL: "https://openrouter.ai/docs/api/api-reference/api-keys/get-current-key", Header: "Authorization", Prefix: "Bearer ", Field: "data", State: ResponseOpenRouter},
	"tavily":             {URL: "https://api.tavily.com/usage", DocsURL: "https://docs.tavily.com/documentation/api-reference/endpoint/usage", Header: "Authorization", Prefix: "Bearer ", Field: "key", State: ResponseTavily},
	"perplexity":         {URL: "https://api.perplexity.ai/v1/models", DocsURL: "https://github.com/perplexityai/perplexity-py/blob/main/api.md#models", Header: "Authorization", Prefix: "Bearer ", Field: "data"},
	"brave-search-admin": {URL: "https://api.search.brave.com/admin/v1/me", DocsURL: "https://api-dashboard.search.brave.com/documentation/guides/admin-api#authentication", Header: "Authorization", Prefix: "Bearer ", Field: "status", State: ResponseBraveAdmin},
	"openai":             {URL: "https://api.openai.com/v1/models", DocsURL: "https://platform.openai.com/docs/api-reference/models/list", Header: "Authorization", Prefix: "Bearer ", Field: "data"},
	"anthropic":          {URL: "https://api.anthropic.com/v1/models", DocsURL: "https://docs.anthropic.com/en/api/models-list", Header: "x-api-key", Field: "data", Headers: map[string]string{"anthropic-version": "2023-06-01"}},
	"gemini":             {URL: "https://generativelanguage.googleapis.com/v1beta/models", DocsURL: "https://ai.google.dev/api/models", Header: "x-goog-api-key", Field: "models"},
	"groq":               {URL: "https://api.groq.com/openai/v1/models", DocsURL: "https://console.groq.com/docs/api-reference#list-models", Header: "Authorization", Prefix: "Bearer ", Field: "data"},
	"mistral":            {URL: "https://api.mistral.ai/v1/models", DocsURL: "https://docs.mistral.ai/api/endpoint/models", Header: "Authorization", Prefix: "Bearer ", Field: "data"},
	"cohere":             {URL: "https://api.cohere.com/v1/models", DocsURL: "https://docs.cohere.com/v1/reference/list-models", Header: "Authorization", Prefix: "Bearer ", Field: "models"},
	"replicate":          {URL: "https://api.replicate.com/v1/account", DocsURL: "https://replicate.com/docs/reference/http#accounts.get", Header: "Authorization", Prefix: "Bearer ", Field: "username", State: ResponseAccountName},
	"elevenlabs":         {URL: "https://api.elevenlabs.io/v1/user", DocsURL: "https://elevenlabs.io/docs/api-reference/user/get", Header: "xi-api-key", Field: "user_id", State: ResponseAccountName},
	"deepgram":           {URL: "https://api.deepgram.com/v1/projects", DocsURL: "https://developers.deepgram.com/reference/get-projects", Header: "Authorization", Prefix: "Token ", Field: "projects"},
	"deepseek":           {URL: "https://api.deepseek.com/models", DocsURL: "https://api-docs.deepseek.com/api/list-models/", Header: "Authorization", Prefix: "Bearer ", Field: "data"},
	"xai":                {URL: "https://api.x.ai/v1/models", DocsURL: "https://docs.x.ai/api-reference#operation/listModels", Header: "Authorization", Prefix: "Bearer ", Field: "data"},
	"cerebras":           {URL: "https://api.cerebras.ai/v1/models", DocsURL: "https://inference-docs.cerebras.ai/api-reference/models/list-models", Header: "Authorization", Prefix: "Bearer ", Field: "data"},
	"vercel":             {URL: "https://api.vercel.com/v2/user", DocsURL: "https://vercel.com/docs/rest-api/endpoints#user", Header: "Authorization", Prefix: "Bearer ", Field: "user", State: ResponseObject},
	"supabase":           {URL: "https://api.supabase.com/v1/projects", DocsURL: "https://supabase.com/docs/reference/api/v1-list-all-projects", Header: "Authorization", Prefix: "Bearer ", Field: "$items"},
	"cloudflare":         {URL: "https://api.cloudflare.com/client/v4/user/tokens/verify", DocsURL: "https://developers.cloudflare.com/fundamentals/api/get-started/token-formats/", Header: "Authorization", Prefix: "Bearer ", Field: "result", State: ResponseCloudflareToken},
	"sentry":             {URL: "https://sentry.io/api/0/", DocsURL: "https://docs.sentry.io/api/users/retrieve-the-current-credentials/", Header: "Authorization", Prefix: "Bearer ", Field: "auth", State: ResponseObject},
	"notion":             {URL: "https://api.notion.com/v1/users/me", DocsURL: "https://developers.notion.com/reference/get-self", Header: "Authorization", Prefix: "Bearer ", Field: "id", Headers: map[string]string{"Notion-Version": "2026-12-01"}, State: ResponseAccountName},
	"openalex":           {URL: "https://api.openalex.org/rate-limit", DocsURL: "https://help.openalex.org/api/authentication/#keeping-tabs-on-your-usage", Header: "Authorization", Prefix: "Bearer ", Field: "rate_limit", State: ResponseObject},
	"stripe":             {URL: "https://api.stripe.com/v1/account", DocsURL: "https://docs.stripe.com/api/accounts/retrieve", AuthStyle: AuthBasic, Header: "Authorization", Field: "id", State: ResponseAccountName},
	"huggingface":        {URL: "https://huggingface.co/api/whoami-v2", DocsURL: "https://huggingface.co/docs/hub/api", Header: "Authorization", Prefix: "Bearer ", Field: "name", State: ResponseAccountName},
	"pexels":             {URL: "https://api.pexels.com/v1/curated", DocsURL: "https://www.pexels.com/api/documentation/#photos-curated", Header: "Authorization", Field: "photos"},
	"unsplash":           {URL: "https://api.unsplash.com/photos", DocsURL: "https://unsplash.com/documentation#list-photos", Header: "Authorization", Prefix: "Client-ID ", Field: "$items"},
	"voyage":             {URL: "https://api.voyageai.com/v1/files", DocsURL: "https://docs.voyageai.com/reference/list-files", Header: "Authorization", Prefix: "Bearer ", Field: "data"},
	"linear":             {Method: "POST", Body: `{"query":"query VrooliConnectionCheck { viewer { id } }"}`, URL: "https://api.linear.app/graphql", DocsURL: "https://developers.linear.app/docs/graphql/working-with-the-graphql-api", Header: "Authorization", Field: "data.viewer", ErrorField: "errors", State: ResponseLinearViewer},
	"figma":              {URL: "https://api.figma.com/v1/me", DocsURL: "https://developers.figma.com/docs/rest-api/users-endpoints/", Header: "X-Figma-Token", Field: "id", State: ResponseAccountName},
	"railway":            {Method: "POST", Body: `{"query":"query VrooliConnectionCheck { me { id name email } }"}`, URL: "https://backboard.railway.com/graphql/v2", DocsURL: "https://docs.railway.com/integrations/api", Header: "Authorization", Prefix: "Bearer ", Field: "data.me", ErrorField: "errors", State: ResponseObject},
	"slack":              {Method: "POST", URL: "https://slack.com/api/auth.test", DocsURL: "https://docs.slack.dev/reference/methods/auth.test/", Header: "Authorization", Prefix: "Bearer ", Field: "ok", State: ResponseSlackAuth},
}

func CheckFor(id string) (Verification, bool) {
	c, ok := checks[id]
	c.Headers = maps.Clone(c.Headers)
	return c, ok
}
