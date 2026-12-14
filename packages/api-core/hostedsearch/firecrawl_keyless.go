package hostedsearch

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/vrooli/cli-core/mcpcatalog"
)

type keylessFirecrawl struct{ client }

// NewFirecrawlKeyless uses only the public built-in endpoint. Local overlays,
// API keys and arbitrary MCP tools are outside the web-search contract.
func NewFirecrawlKeyless(doer Doer) (Provider, error) {
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		return nil, err
	}
	server, ok := catalog.PublicToolServer("firecrawl")
	if !ok {
		return nil, errors.New("keyless Firecrawl endpoint unavailable")
	}
	c := newClient("firecrawl-keyless", server.URL, "", "", doer)
	c.headers.Set("Accept", "application/json, text/event-stream")
	return keylessFirecrawl{c}, nil
}

func (p keylessFirecrawl) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
	const id = "web-search"
	limit = max(1, min(limit, 100))
	// This stateless endpoint accepts a single request per query, preserving
	// the search governor's one-call accounting.
	resp, err := p.post(ctx, map[string]any{
		"jsonrpc": "2.0", "id": id, "method": "tools/call",
		"params": map[string]any{"name": "firecrawl_search", "arguments": map[string]any{"query": query, "objective": "Find relevant public web sources for this query", "limit": limit}},
	})
	if err != nil {
		return SearchPage{}, err
	}
	defer resp.Body.Close()
	raw, err := mcpcatalog.ReadHTTPResult(resp, id)
	if err != nil {
		return SearchPage{}, err
	}
	var result struct {
		IsError bool
		Content []struct{ Type, Text string }
	}
	var output firecrawlResult
	if json.Unmarshal(raw, &result) != nil || result.IsError || len(result.Content) != 1 || result.Content[0].Type != "text" || json.Unmarshal([]byte(result.Content[0].Text), &output) != nil {
		return SearchPage{}, errors.New("keyless Firecrawl search failed or returned invalid content")
	}
	return output.page(p.name, limit)
}
