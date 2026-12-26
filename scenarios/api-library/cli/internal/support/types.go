package support

import (
	"encoding/json"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

// API mirrors the API struct exposed by the api-library service.
type API struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Provider         string     `json:"provider"`
	Description      string     `json:"description,omitempty"`
	BaseURL          string     `json:"base_url,omitempty"`
	DocumentationURL string     `json:"documentation_url,omitempty"`
	PricingURL       string     `json:"pricing_url,omitempty"`
	Category         string     `json:"category,omitempty"`
	Status           string     `json:"status,omitempty"`
	AuthType         string     `json:"auth_type,omitempty"`
	Tags             []string   `json:"tags,omitempty"`
	Capabilities     []string   `json:"capabilities,omitempty"`
	Version          string     `json:"version,omitempty"`
	CreatedAt        *time.Time `json:"created_at,omitempty"`
	UpdatedAt        *time.Time `json:"updated_at,omitempty"`
	LastRefreshed    *time.Time `json:"last_refreshed,omitempty"`
	SourceURL        string     `json:"source_url,omitempty"`
}

// Note mirrors a note entry attached to an API.
type Note struct {
	ID        string     `json:"id"`
	APIID     string     `json:"api_id,omitempty"`
	Content   string     `json:"content"`
	Type      string     `json:"type,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	CreatedBy string     `json:"created_by,omitempty"`
}

// SearchResult mirrors one hit from /search.
type SearchResult struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Provider       string   `json:"provider"`
	Description    string   `json:"description,omitempty"`
	RelevanceScore float64  `json:"relevance_score,omitempty"`
	Configured     bool     `json:"configured,omitempty"`
	PricingSummary string   `json:"pricing_summary,omitempty"`
	Category       string   `json:"category,omitempty"`
	MinPrice       *float64 `json:"min_price,omitempty"`
}

// IntegrationDirectory contains supported integrations and unreviewed leads.
type IntegrationDirectory struct {
	Total      int                `json:"total"`
	KindTotals map[string]int     `json:"kind_totals"`
	Results    []IntegrationEntry `json:"results"`
}

type IntegrationEntry struct {
	ID                string                 `json:"id"`
	Name              string                 `json:"name"`
	Kind              string                 `json:"kind"`
	Description       string                 `json:"description"`
	URL               string                 `json:"url,omitempty"`
	Category          string                 `json:"category,omitempty"`
	Scope             string                 `json:"scope,omitempty"`
	Offer             string                 `json:"offer,omitempty"`
	Trust             string                 `json:"trust"`
	Scholarly         string                 `json:"scholarly,omitempty"`
	AgentTools        []string               `json:"agent_tools,omitempty"`
	ProviderID        string                 `json:"provider_id,omitempty"`
	AccessMode        string                 `json:"access_mode,omitempty"`
	PublicMCP         string                 `json:"public_mcp,omitempty"`
	BoundSearch       bool                   `json:"bound_search,omitempty"`
	KeyPage           string                 `json:"key_page,omitempty"`
	ProviderCheck     string                 `json:"provider_check,omitempty"`
	ProviderCheckDocs string                 `json:"provider_check_docs,omitempty"`
	ProviderCheckNote string                 `json:"provider_check_note,omitempty"`
	Warnings          []string               `json:"warnings,omitempty"`
	Tools             []string               `json:"tools,omitempty"`
	ToolMatches       []mcpcatalog.ToolGuide `json:"tool_matches,omitempty"`
	SourceName        string                 `json:"source_name,omitempty"`
	SourceURL         string                 `json:"source_url,omitempty"`
	LicenseURL        string                 `json:"license_url,omitempty"`
	RightsNote        string                 `json:"rights_note,omitempty"`
}

type SearchResponse struct {
	Integrations IntegrationDirectory `json:"integrations"`
	Results      []SearchResult       `json:"results"`
	Count        int                  `json:"count"`
	Query        string               `json:"query"`
	Method       string               `json:"method"`
}

// APIDetailResponse mirrors the /apis/{id} response shape.
type APIDetailResponse struct {
	API   API    `json:"api"`
	Notes []Note `json:"notes"`
}

// ResearchResponse mirrors the /request-research 201 body.
type ResearchResponse struct {
	ResearchID    string `json:"research_id"`
	Status        string `json:"status"`
	EstimatedTime int    `json:"estimated_time"`
}

// ConfiguredAPI is one entry returned by /configured.
type ConfiguredAPI struct {
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	Provider          string     `json:"provider"`
	Description       string     `json:"description,omitempty"`
	Category          string     `json:"category,omitempty"`
	Environment       string     `json:"environment,omitempty"`
	ConfigurationDate *time.Time `json:"configuration_date,omitempty"`
}

// CategoryCount is a category summary returned by /categories.
type CategoryCount struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// TagCount is a tag summary returned by /tags.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// WebhookSubscription mirrors a webhook row.
type WebhookSubscription struct {
	ID            string     `json:"id"`
	URL           string     `json:"url"`
	Events        []string   `json:"events,omitempty"`
	Active        bool       `json:"active"`
	CreatedAt     *time.Time `json:"created_at,omitempty"`
	LastTriggered *time.Time `json:"last_triggered,omitempty"`
	FailureCount  int        `json:"failure_count,omitempty"`
}

// Snippet mirrors an integration snippet.
type Snippet struct {
	ID                string                 `json:"id"`
	APIID             string                 `json:"api_id,omitempty"`
	Title             string                 `json:"title"`
	Description       string                 `json:"description,omitempty"`
	Language          string                 `json:"language,omitempty"`
	Framework         string                 `json:"framework,omitempty"`
	Code              string                 `json:"code,omitempty"`
	SnippetType       string                 `json:"snippet_type,omitempty"`
	Tags              []string               `json:"tags,omitempty"`
	Tested            bool                   `json:"tested,omitempty"`
	Official          bool                   `json:"official,omitempty"`
	CommunityVerified bool                   `json:"community_verified,omitempty"`
	UsageCount        int                    `json:"usage_count,omitempty"`
	HelpfulCount      int                    `json:"helpful_count,omitempty"`
	NotHelpfulCount   int                    `json:"not_helpful_count,omitempty"`
	APIName           string                 `json:"api_name,omitempty"`
	APIProvider       string                 `json:"api_provider,omitempty"`
	CreatedAt         *time.Time             `json:"created_at,omitempty"`
	Dependencies      map[string]interface{} `json:"dependencies,omitempty"`
}

// Recipe mirrors an integration recipe.
type Recipe struct {
	ID                   string                 `json:"id"`
	APIID                string                 `json:"api_id,omitempty"`
	Name                 string                 `json:"name"`
	Description          string                 `json:"description,omitempty"`
	UseCase              string                 `json:"use_case,omitempty"`
	ExpectedOutcome      string                 `json:"expected_outcome,omitempty"`
	EstimatedTimeMinutes int                    `json:"estimated_time_minutes,omitempty"`
	DifficultyLevel      string                 `json:"difficulty_level,omitempty"`
	TimesUsed            int                    `json:"times_used,omitempty"`
	SuccessRate          float64                `json:"success_rate,omitempty"`
	Rating               float64                `json:"rating,omitempty"`
	RatingCount          int                    `json:"rating_count,omitempty"`
	Tags                 []string               `json:"tags,omitempty"`
	CreatedBy            string                 `json:"created_by,omitempty"`
	CreatedAt            *time.Time             `json:"created_at,omitempty"`
	UpdatedAt            *time.Time             `json:"updated_at,omitempty"`
	Steps                json.RawMessage        `json:"steps,omitempty"`
	Prerequisites        map[string]interface{} `json:"prerequisites,omitempty"`
	RelatedAPIIDs        []string               `json:"related_api_ids,omitempty"`
}

// RecipesEnvelope mirrors {recipes, count}.
type RecipesEnvelope struct {
	Recipes []Recipe `json:"recipes"`
	Count   int      `json:"count"`
}

// SnippetsEnvelope mirrors {snippets, count}.
type SnippetsEnvelope struct {
	Snippets []Snippet `json:"snippets"`
	Count    int       `json:"count"`
}

// APIVersion mirrors an /apis/{id}/versions row.
type APIVersion struct {
	ID              string     `json:"id"`
	APIID           string     `json:"api_id,omitempty"`
	Version         string     `json:"version"`
	ChangeSummary   string     `json:"change_summary,omitempty"`
	BreakingChanges bool       `json:"breaking_changes,omitempty"`
	CreatedAt       *time.Time `json:"created_at,omitempty"`
}
