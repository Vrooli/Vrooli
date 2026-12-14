package hostedsearch

import (
	"context"
	"fmt"
)

type tavily struct{ client }
type brave struct{ client }

func NewTavily(key string, doer Doer) Provider {
	return tavily{newClient("tavily", "https://api.tavily.com/search", "Authorization", "Bearer "+key, doer)}
}

func NewBrave(key string, doer Doer) Provider {
	return brave{newClient("brave-search", "https://api.search.brave.com/res/v1/web/search", "X-Subscription-Token", key, doer)}
}

func (p tavily) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
	limit = max(1, min(limit, 20))
	// Use basic search only. Synthesis and full-page fetches are separate
	// operations owned by the research pipeline.
	input := map[string]any{"query": query, "max_results": limit, "search_depth": "basic", "include_answer": false, "include_raw_content": false}
	var output struct {
		Results *[]struct{ URL, Title, Content string }
	}
	if err := p.search(ctx, input, &output); err != nil {
		return SearchPage{}, err
	}
	if output.Results == nil {
		return SearchPage{}, fmt.Errorf("tavily: search response missing results")
	}
	rows := *output.Results
	page := SearchPage{Results: make([]RawResult, 0, min(limit, len(rows)))}
	for _, hit := range rows[:min(limit, len(rows))] {
		page.Results = append(page.Results, RawResult{URL: hit.URL, Title: hit.Title, Content: hit.Content, Engine: p.name})
	}
	return page, nil
}

func (p brave) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
	limit = max(1, min(limit, 20))
	input := map[string]any{"q": query, "count": limit, "text_decorations": false, "extra_snippets": false}
	var output struct{ Web struct{ Results *[]webHit } }
	if err := p.search(ctx, input, &output); err != nil {
		return SearchPage{}, err
	}
	return webPage(p.name, output.Web.Results, limit)
}

type webHit struct{ URL, Title, Description string }

func webPage(name string, hits *[]webHit, limit int) (SearchPage, error) {
	if hits == nil {
		return SearchPage{}, fmt.Errorf("%s: search response missing web results", name)
	}
	rows := *hits
	page := SearchPage{Results: make([]RawResult, 0, min(limit, len(rows)))}
	for _, hit := range rows[:min(limit, len(rows))] {
		page.Results = append(page.Results, RawResult{URL: hit.URL, Title: hit.Title, Content: hit.Description, Engine: name})
	}
	return page, nil
}
