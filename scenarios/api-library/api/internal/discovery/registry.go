package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	mcpregistry "github.com/vrooli/mcp-registry"
	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
)

const (
	registryLimit    = 20
	registryMaxBytes = 2 << 20
)

type registrySearchResponse struct {
	Results     []registrySearchResult `json:"results"`
	NextCursor  string                 `json:"next_cursor,omitempty"`
	Source      string                 `json:"source"`
	SourceURL   string                 `json:"source_url"`
	TermsURL    string                 `json:"terms_url"`
	LicenseURL  string                 `json:"license_url"`
	Trust       string                 `json:"trust"`
	SearchedFor string                 `json:"searched_for"`
}

type registrySearchResult struct {
	Name           string `json:"name"`
	Title          string `json:"title,omitempty"`
	Description    string `json:"description,omitempty"`
	Version        string `json:"version"`
	Website        string `json:"website,omitempty"`
	RecordURL      string `json:"record_url"`
	PublishedAt    string `json:"published_at,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
	Hosted         bool   `json:"hosted"`
	Packaged       bool   `json:"packaged"`
	Trust          string `json:"trust"`
	RegistryStatus string `json:"registry_status"`
	Latest         bool   `json:"latest"`
}

// RegistryHandler searches the public MCP Registry only on an explicit query.
// Registry metadata is unreviewed discovery input and never authorizes install.
func RegistryHandler(w http.ResponseWriter, r *http.Request) {
	RegistryHandlerWithClient(&http.Client{Timeout: 10 * time.Second})(w, r)
}

// RegistryHandlerWithClient keeps network behavior injectable for deterministic
// tests while pinning the production destination to the official registry.
func RegistryHandlerWithClient(client *http.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		serveRegistrySearch(w, r, client)
	}
}

func serveRegistrySearch(w http.ResponseWriter, r *http.Request, client *http.Client) {
	if !allowRegistrySearchMethod(w, r) {
		return
	}
	query, cursor, ok := registrySearchInput(w, r)
	if !ok {
		return
	}
	if client == nil {
		httpjson.Error(w, http.StatusBadGateway, "registry search unavailable")
		return
	}
	page, ok := fetchRegistryPage(w, r, client, query, cursor)
	if !ok {
		return
	}
	writeRegistrySearch(w, query, page)
}

func allowRegistrySearchMethod(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	httpjson.Error(w, http.StatusMethodNotAllowed, "GET required")
	return false
}

func registrySearchInput(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	query := strings.TrimSpace(r.URL.Query().Get("search"))
	if err := mcpregistry.ValidateSearchQuery(query); err != nil {
		httpjson.Error(w, http.StatusBadRequest, err.Error())
		return "", "", false
	}
	cursor := r.URL.Query().Get("cursor")
	if err := mcpregistry.ValidateCursor(cursor); err != nil {
		httpjson.Error(w, http.StatusBadRequest, err.Error())
		return "", "", false
	}
	return query, cursor, true
}

func fetchRegistryPage(w http.ResponseWriter, r *http.Request, client *http.Client, query, cursor string) (mcpregistry.Page, bool) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	request, ok := newRegistryRequest(ctx, w, query, cursor)
	if !ok {
		return mcpregistry.Page{}, false
	}
	safeClient := *client
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := safeClient.Do(request)
	if err != nil {
		httpjson.Error(w, http.StatusBadGateway, "registry search unavailable")
		return mcpregistry.Page{}, false
	}
	defer response.Body.Close()
	if !validRegistryResponse(response) {
		httpjson.Error(w, http.StatusBadGateway, "registry search unavailable")
		return mcpregistry.Page{}, false
	}
	return parseRegistryResponse(w, response, cursor)
}

func newRegistryRequest(ctx context.Context, w http.ResponseWriter, query, cursor string) (*http.Request, bool) {
	params := url.Values{"search": {query}, "version": {"latest"}, "limit": {fmt.Sprint(registryLimit)}}
	if cursor != "" {
		params.Set("cursor", cursor)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, mcpregistry.Endpoint+"?"+params.Encode(), nil)
	if err != nil {
		httpjson.Error(w, http.StatusBadGateway, "registry search unavailable")
		return nil, false
	}
	request.Header.Set("Accept", "application/json")
	return request, true
}

func validRegistryResponse(response *http.Response) bool {
	return response.StatusCode == http.StatusOK && response.Request != nil && response.Request.URL.Host == "registry.modelcontextprotocol.io"
}

func parseRegistryResponse(w http.ResponseWriter, response *http.Response, cursor string) (mcpregistry.Page, bool) {
	body, err := io.ReadAll(io.LimitReader(response.Body, registryMaxBytes+1))
	if err != nil || len(body) > registryMaxBytes {
		httpjson.Error(w, http.StatusBadGateway, "registry response exceeds the size limit")
		return mcpregistry.Page{}, false
	}
	page, err := mcpregistry.ParsePage(body, cursor, registryLimit)
	if err != nil {
		httpjson.Error(w, http.StatusBadGateway, "invalid registry response")
		return mcpregistry.Page{}, false
	}
	return page, true
}

func writeRegistrySearch(w http.ResponseWriter, query string, page mcpregistry.Page) {
	out := registrySearchResponse{
		Results: []registrySearchResult{}, Source: "Official MCP Registry", SourceURL: "https://github.com/modelcontextprotocol/registry",
		TermsURL:   "https://github.com/modelcontextprotocol/registry/blob/main/docs/modelcontextprotocol-io/terms-of-service.mdx",
		LicenseURL: "https://creativecommons.org/publicdomain/zero/1.0/", Trust: "unreviewed", SearchedFor: query,
	}
	for _, listing := range page.Results {
		out.Results = append(out.Results, registrySearchResult{
			Name: listing.Name, Title: listing.Title, Description: listing.Description,
			Version: listing.Version, Website: listing.Website, RecordURL: listing.RecordURL,
			PublishedAt: listing.PublishedAt, UpdatedAt: listing.UpdatedAt,
			Hosted: listing.Hosted, Packaged: listing.Packaged, Trust: listing.Trust, RegistryStatus: listing.Status, Latest: listing.Latest,
		})
	}
	out.NextCursor = page.NextCursor
	encoded, err := json.Marshal(out)
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "registry response unavailable")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(encoded, '\n'))
}
