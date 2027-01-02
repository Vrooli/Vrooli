// Package hostedsearch adapts remote search APIs to live web search.
package hostedsearch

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

// Doer is the narrow outbound request seam for hosted providers.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

const maxResponseBytes = 2 << 20

type client struct {
	name     string
	endpoint string
	headers  http.Header
	doer     Doer
}

func newClient(name, endpoint, header, credential string, doer Doer) client {
	if doer == nil {
		doer = &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	headers := make(http.Header)
	if header != "" {
		headers.Set(header, credential)
	}
	headers.Set("Content-Type", "application/json")
	return client{name, endpoint, headers, doer}
}

func (c client) post(ctx context.Context, input any) (*http.Response, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("%s: encode search request: %w", c.name, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%s: build search request: %w", c.name, err)
	}
	return c.send(req)
}

func (c client) get(ctx context.Context, params url.Values, output any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return fmt.Errorf("%s: invalid search endpoint", c.name)
	}
	req.URL.RawQuery = params.Encode()
	resp, err := c.send(req)
	if err != nil {
		// Transport errors may contain the full query URL.
		if _, ok := err.(*UpstreamStatusError); ok {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s: request failed", c.name)
	}
	return c.decode(resp, output)
}

func (c client) send(req *http.Request) (*http.Response, error) {
	req.Header = c.headers.Clone()
	resp, err := c.doer.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: search request: %w", c.name, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, &UpstreamStatusError{Provider: c.name, StatusCode: resp.StatusCode}
	}
	return resp, nil
}

func (c client) search(ctx context.Context, input, output any) error {
	resp, err := c.post(ctx, input)
	if err != nil {
		return err
	}
	return c.decode(resp, output)
}

func (c client) decode(resp *http.Response, output any) error {
	defer resp.Body.Close()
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

func NewExa(key string, doer Doer) Provider {
	return exa{newClient("exa", "https://api.exa.ai/search", "X-API-Key", key, doer)}
}

func (p exa) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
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
		return SearchPage{}, err
	}
	if output.Results == nil {
		return SearchPage{}, fmt.Errorf("exa: search response missing results")
	}
	results := *output.Results
	page := SearchPage{Results: make([]RawResult, 0, min(limit, len(results)))}
	for _, hit := range results[:min(limit, len(results))] {
		page.Results = append(page.Results, RawResult{
			URL: hit.URL, Title: hit.Title, Content: strings.Join(hit.Highlights, " "), Engine: p.name,
		})
	}
	return page, nil
}

type firecrawl struct{ client }
type jina struct{ client }

func NewJina(key string, doer Doer) Provider {
	c := newClient("jina", "https://s.jina.ai/search", "Authorization", "Bearer "+key, doer)
	c.headers.Set("Accept", "application/json")
	return jina{c}
}

func (p jina) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
	limit = max(1, min(limit, 20))
	var output struct {
		Data *[]struct {
			URL     string `json:"url"`
			Title   string `json:"title"`
			Content string `json:"content"`
		}
	}
	if err := p.search(ctx, map[string]any{"q": query, "num": limit}, &output); err != nil {
		return SearchPage{}, err
	}
	if output.Data == nil {
		return SearchPage{}, fmt.Errorf("jina: search response missing results")
	}
	rows := *output.Data
	page := SearchPage{Results: make([]RawResult, 0, min(limit, len(rows)))}
	for _, hit := range rows[:min(limit, len(rows))] {
		page.Results = append(page.Results, RawResult{URL: hit.URL, Title: hit.Title, Content: hit.Content, Engine: p.name})
	}
	return page, nil
}

func NewFirecrawl(key string, doer Doer) Provider {
	return firecrawl{newClient("firecrawl", "https://api.firecrawl.dev/v2/search", "Authorization", "Bearer "+key, doer)}
}

func (p firecrawl) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
	limit = max(1, min(limit, 100))
	input := map[string]any{
		"query": query, "limit": limit, "sources": []map[string]string{{"type": "web"}},
		"domainTools": false,
	}
	var output firecrawlResult
	if err := p.search(ctx, input, &output); err != nil {
		return SearchPage{}, err
	}
	return output.page(p.name, limit)
}

type firecrawlResult struct {
	Success bool
	Warning string
	Data    *struct {
		Web *[]webHit
	}
}

func (output firecrawlResult) page(name string, limit int) (SearchPage, error) {
	if !output.Success || output.Data == nil {
		return SearchPage{}, fmt.Errorf("firecrawl: unsuccessful search response")
	}
	page, err := webPage(name, output.Data.Web, limit)
	if err != nil {
		return SearchPage{}, err
	}
	if strings.TrimSpace(output.Warning) != "" {
		page.UnresponsiveEngines = []EngineIssue{{
			Engine: name,
			Reason: "upstream reported a search warning",
		}}
	}
	return page, nil
}

// The catalog is closed. Callers select a provider, never a destination.
var keyed = map[string]struct {
	env   string
	build func(string, Doer) Provider
}{
	"semantic-scholar": {"SEMANTIC_SCHOLAR_API_KEY", newSemanticScholar},
	"perplexity":       {"PERPLEXITY_API_KEY", newPerplexity},
	"pexels":           {"PEXELS_API_KEY", newPexels},
	"unsplash":         {"UNSPLASH_ACCESS_KEY", newUnsplash},
	"exa":              {"EXA_API_KEY", NewExa},
	"firecrawl":        {"FIRECRAWL_API_KEY", NewFirecrawl},
	"tavily":           {"TAVILY_API_KEY", NewTavily},
	"brave-search":     {"BRAVE_SEARCH_API_KEY", NewBrave},
	"jina":             {"JINA_API_KEY", NewJina},
}

func KeyEnv(name string) (string, bool) {
	spec, ok := keyed[name]
	return spec.env, ok
}

func Keyed(name, key string, doer Doer) (Provider, error) {
	spec, ok := keyed[name]
	if !ok {
		return nil, fmt.Errorf("unsupported search provider")
	}
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, "\r\n\x00") {
		return nil, fmt.Errorf("%s requires %s", name, spec.env)
	}
	return spec.build(key, doer), nil
}
