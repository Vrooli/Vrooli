// Package searxng adapts the SearXNG HTTP search endpoint.
package searxng

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/hostedsearch"
	"web-search/internal/httpc"
)

// DefaultSearxngURL is the SearXNG base URL used when SEARXNG_URL is unset.
const DefaultSearxngURL = "http://localhost:8280"

// defaultClientTimeout bounds a single SearXNG round-trip.
const defaultClientTimeout = 10 * time.Second

// searxngEnvelope is the top-level SearXNG JSON response shape.
type searxngEnvelope struct {
	Results []hostedsearch.RawResult `json:"results"`
	// Entries are [engine, reason] pairs (a third "suspended" element may be
	// present on some versions).
	UnresponsiveEngines [][]json.RawMessage `json:"unresponsive_engines"`
}

// Client is the SearXNG adapter: GET {BaseURL}/search with
// format=json over the injected httpc.Doer seam.
type Client struct {
	BaseURL string
	Doer    httpc.Doer
	Timeout time.Duration
}

// NewClient constructs an HTTP SearXNG client. An empty baseURL
// falls back to DefaultSearxngURL; a nil doer falls back to a timeout-bounded
// *http.Client.
func NewClient(baseURL string, doer httpc.Doer) *Client {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		baseURL = DefaultSearxngURL
	}
	if doer == nil {
		doer = &http.Client{Timeout: defaultClientTimeout}
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Doer:    doer,
		Timeout: defaultClientTimeout,
	}
}

// Search performs the live SearXNG query and decodes the JSON envelope.
func (c *Client) Search(ctx context.Context, query string, limit int) (hostedsearch.SearchPage, error) {
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}

	q := url.Values{}
	q.Set("q", query)
	q.Set("format", "json")
	endpoint := c.BaseURL + "/search?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return hostedsearch.SearchPage{}, fmt.Errorf("livesearch: build searxng request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.Doer.Do(req)
	if err != nil {
		return hostedsearch.SearchPage{}, fmt.Errorf("livesearch: searxng request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return hostedsearch.SearchPage{}, &hostedsearch.UpstreamStatusError{Provider: "searxng", StatusCode: resp.StatusCode}
	}

	var env searxngEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return hostedsearch.SearchPage{}, fmt.Errorf("livesearch: decode searxng response: %w", err)
	}

	results := env.Results
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return hostedsearch.SearchPage{
		Results:             results,
		UnresponsiveEngines: decodeUnresponsiveEngines(env.UnresponsiveEngines),
	}, nil
}

// decodeUnresponsiveEngines maps the loose [engine, reason] tuples onto typed
// issues, tolerating malformed entries.
func decodeUnresponsiveEngines(entries [][]json.RawMessage) []hostedsearch.EngineIssue {
	if len(entries) == 0 {
		return nil
	}
	issues := make([]hostedsearch.EngineIssue, 0, len(entries))
	for _, entry := range entries {
		issue := hostedsearch.EngineIssue{}
		if len(entry) > 0 {
			_ = json.Unmarshal(entry[0], &issue.Engine)
		}
		if len(entry) > 1 {
			_ = json.Unmarshal(entry[1], &issue.Reason)
		}
		if issue.Engine != "" {
			issues = append(issues, issue)
		}
	}
	if len(issues) == 0 {
		return nil
	}
	return issues
}

// Compile-time guarantee that the production client satisfies the seam.
var _ hostedsearch.Provider = (*Client)(nil)
