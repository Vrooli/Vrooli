package hostedsearch

import (
	"context"
	"fmt"
)

// Provider supplies live web hits and per-query engine issues.
type Provider interface {
	Search(ctx context.Context, query string, limit int) (SearchPage, error)
}

// RawResult carries the fields live search uses from an upstream hit.
type RawResult struct {
	URL      string  `json:"url"`
	Title    string  `json:"title"`
	Content  string  `json:"content"`
	Engine   string  `json:"engine"`
	Score    float64 `json:"score"`
	Category string  `json:"category"`
}

// EngineIssue describes one upstream engine that did not contribute to a query.
type EngineIssue struct {
	Engine string
	Reason string
}

// SearchPage carries results and the provider's per-query degradation signal.
type SearchPage struct {
	Results             []RawResult
	UnresponsiveEngines []EngineIssue
}

// UpstreamStatusError carries an HTTP failure without retaining its response body.
type UpstreamStatusError struct {
	Provider   string
	StatusCode int
}

func (e *UpstreamStatusError) Error() string {
	return fmt.Sprintf("%s: search returned HTTP %d", e.Provider, e.StatusCode)
}
