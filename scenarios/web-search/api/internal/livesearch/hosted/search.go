// Package hosted adapts remote search APIs to live web search.
package hosted

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"web-search/internal/httpc"
	"web-search/internal/livesearch/contracts"
)

const maxResponseBytes = 2 << 20

type client struct {
	name     string
	endpoint string
	headers  http.Header
	doer     httpc.Doer
}

func newClient(name, endpoint, header, credential string, doer httpc.Doer) client {
	if doer == nil {
		doer = &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	headers := make(http.Header)
	headers.Set(header, credential)
	headers.Set("Content-Type", "application/json")
	return client{name, endpoint, headers, doer}
}

func (c client) search(ctx context.Context, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("%s: encode search request: %w", c.name, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%s: build search request: %w", c.name, err)
	}
	req.Header = c.headers.Clone()
	resp, err := c.doer.Do(req)
	if err != nil {
		return fmt.Errorf("%s: search request: %w", c.name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &contracts.UpstreamStatusError{Provider: c.name, StatusCode: resp.StatusCode}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("%s: read search response: %w", c.name, err)
	}
	if len(raw) > maxResponseBytes {
		return fmt.Errorf("%s: search response exceeded %d bytes", c.name, maxResponseBytes)
	}
	if err := json.Unmarshal(raw, output); err != nil {
		return fmt.Errorf("%s: decode search response: %w", c.name, err)
	}
	return nil
}

type exa struct{ client }

func NewExa(key string, doer httpc.Doer) contracts.Provider {
	return exa{newClient("exa", "https://api.exa.ai/search", "X-API-Key", key, doer)}
}

func (p exa) Search(ctx context.Context, query string, limit int) (contracts.SearchPage, error) {
	limit = max(1, min(limit, 100))
	input := map[string]any{"query": query, "numResults": limit, "contents": map[string]bool{"highlights": true}}
	var output struct {
		Results *[]struct {
			URL        string
			Title      string
			Highlights []string
		}
	}
	if err := p.search(ctx, input, &output); err != nil {
		return contracts.SearchPage{}, err
	}
	if output.Results == nil {
		return contracts.SearchPage{}, fmt.Errorf("exa: search response missing results")
	}
	results := *output.Results
	page := contracts.SearchPage{Results: make([]contracts.RawResult, 0, min(limit, len(results)))}
	for _, hit := range results[:min(limit, len(results))] {
		page.Results = append(page.Results, contracts.RawResult{
			URL: hit.URL, Title: hit.Title, Content: strings.Join(hit.Highlights, " "), Engine: p.name,
		})
	}
	return page, nil
}

type firecrawl struct{ client }

func NewFirecrawl(key string, doer httpc.Doer) contracts.Provider {
	return firecrawl{newClient("firecrawl", "https://api.firecrawl.dev/v2/search", "Authorization", "Bearer "+key, doer)}
}

func (p firecrawl) Search(ctx context.Context, query string, limit int) (contracts.SearchPage, error) {
	limit = max(1, min(limit, 100))
	input := map[string]any{
		"query": query, "limit": limit, "sources": []map[string]string{{"type": "web"}},
		"domainTools": false,
	}
	var output struct {
		Success bool
		Warning string
		Data    *struct {
			Web *[]struct {
				URL         string
				Title       string
				Description string
			}
		}
	}
	if err := p.search(ctx, input, &output); err != nil {
		return contracts.SearchPage{}, err
	}
	if !output.Success || output.Data == nil {
		return contracts.SearchPage{}, fmt.Errorf("firecrawl: unsuccessful search response")
	}
	if output.Data.Web == nil {
		return contracts.SearchPage{}, fmt.Errorf("firecrawl: search response missing web results")
	}
	results := *output.Data.Web
	page := contracts.SearchPage{Results: make([]contracts.RawResult, 0, min(limit, len(results)))}
	if strings.TrimSpace(output.Warning) != "" {
		page.UnresponsiveEngines = []contracts.EngineIssue{{
			Engine: p.name,
			Reason: "upstream reported a search warning",
		}}
	}
	for _, hit := range results[:min(limit, len(results))] {
		page.Results = append(page.Results, contracts.RawResult{
			URL: hit.URL, Title: hit.Title, Content: hit.Description, Engine: p.name,
		})
	}
	return page, nil
}
