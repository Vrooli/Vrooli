package demand

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const liveSearchProcedure = "/vrooli.web_search.v1.livesearch.LiveSearchService/Search"

type ScenarioURLResolver interface {
	ResolveScenarioURLDefault(context.Context, string) (string, error)
}

type LiveSearch struct {
	resolver ScenarioURLResolver
	client   *http.Client
}

func NewLiveSearch(resolver ScenarioURLResolver, client *http.Client) *LiveSearch {
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	return &LiveSearch{resolver: resolver, client: client}
}

func (s *LiveSearch) Search(ctx context.Context, query string, limit int) (SearchSnapshot, error) {
	if s == nil || s.resolver == nil || s.client == nil {
		return SearchSnapshot{}, fmt.Errorf("live-search client is not configured")
	}
	baseURL, err := s.resolver.ResolveScenarioURLDefault(ctx, "web-search")
	if err != nil {
		return SearchSnapshot{}, fmt.Errorf("resolve web-search: %w", err)
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return SearchSnapshot{}, fmt.Errorf("web-search resolved no API URL")
	}
	if limit <= 0 || limit > 10 {
		limit = 10
	}
	body, err := json.Marshal(struct {
		Query      string `json:"query"`
		Limit      int    `json:"limit"`
		Synthesize bool   `json:"synthesize"`
	}{Query: query, Limit: limit})
	if err != nil {
		return SearchSnapshot{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+liveSearchProcedure, bytes.NewReader(body))
	if err != nil {
		return SearchSnapshot{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	snapshot := SearchSnapshot{Queried: true}
	if err != nil {
		return snapshot, fmt.Errorf("call web-search: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return snapshot, fmt.Errorf("web-search returned HTTP %d", resp.StatusCode)
	}
	var decoded struct {
		Results []struct {
			URL      string  `json:"url"`
			Title    string  `json:"title"`
			Snippet  string  `json:"snippet"`
			Engine   string  `json:"engine"`
			Category string  `json:"category"`
			Score    float64 `json:"score"`
		} `json:"results"`
		Degraded       bool   `json:"degraded"`
		DegradedReason string `json:"degradedReason"`
		Cached         bool   `json:"cached"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&decoded); err != nil {
		return snapshot, fmt.Errorf("decode web-search response: %w", err)
	}
	snapshot.Degraded = decoded.Degraded
	snapshot.DegradedReason = decoded.DegradedReason
	snapshot.CacheStatus = "uncached"
	if decoded.Cached {
		snapshot.CacheStatus = "cached"
	}
	for i, result := range decoded.Results {
		parsedURL, parseErr := url.Parse(strings.TrimSpace(result.URL))
		if parseErr != nil || parsedURL.Host == "" || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || strings.TrimSpace(result.Title) == "" {
			continue
		}
		snapshot.Results = append(snapshot.Results, Evidence{
			URL:      parsedURL.String(),
			Title:    result.Title,
			Snippet:  result.Snippet,
			Engine:   result.Engine,
			Category: result.Category,
			Position: i + 1,
			Score:    result.Score,
		})
	}
	return snapshot, nil
}
