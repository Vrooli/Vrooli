package hostedsearch

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type perplexity struct{ client }
type semanticScholar struct{ client }
type pexels struct{ client }
type unsplash struct{ client }

func newPerplexity(key string, d Doer) Provider {
	return perplexity{newClient("perplexity", "https://api.perplexity.ai/search", "Authorization", "Bearer "+key, d)}
}
func newSemanticScholar(key string, d Doer) Provider {
	return semanticScholar{newClient("semantic-scholar", "https://api.semanticscholar.org/graph/v1/paper/search", "x-api-key", key, d)}
}
func newPexels(key string, d Doer) Provider {
	return pexels{newClient("pexels", "https://api.pexels.com/v1/search", "Authorization", key, d)}
}
func newUnsplash(key string, d Doer) Provider {
	return unsplash{newClient("unsplash", "https://api.unsplash.com/search/photos", "Authorization", "Client-ID "+key, d)}
}

func (p perplexity) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
	limit = max(1, min(limit, 20))
	var out struct {
		Results *[]struct{ URL, Title, Snippet string }
	}
	if err := p.search(ctx, map[string]any{"query": query, "max_results": limit}, &out); err != nil {
		return SearchPage{}, err
	}
	if out.Results == nil {
		return SearchPage{}, fmt.Errorf("%s: missing results", p.name)
	}
	page := SearchPage{Results: make([]RawResult, 0, limit)}
	for _, r := range *out.Results {
		page.Results = append(page.Results, RawResult{Engine: p.name, URL: r.URL, Title: r.Title, Content: r.Snippet})
		if len(page.Results) == limit {
			break
		}
	}
	return page, nil
}

func (p semanticScholar) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
	limit = max(1, min(limit, 20))
	var out struct {
		Data  *[]struct{ URL, Title, Abstract string }
		Total *int
	}
	params := url.Values{"query": {query}, "limit": {strconv.Itoa(limit)}, "fields": {"url,title,abstract"}}
	if err := p.get(ctx, params, &out); err != nil {
		return SearchPage{}, err
	}
	if out.Data == nil {
		if out.Total != nil && *out.Total == 0 {
			return SearchPage{Results: []RawResult{}}, nil
		}
		return SearchPage{}, fmt.Errorf("%s: missing papers", p.name)
	}
	page := SearchPage{Results: make([]RawResult, 0, limit)}
	for _, r := range *out.Data {
		page.Results = append(page.Results, RawResult{Engine: p.name, URL: r.URL, Title: r.Title, Content: r.Abstract, Category: "papers"})
		if len(page.Results) == limit {
			break
		}
	}
	return page, nil
}

func photoQuery(query string, limit int) url.Values {
	return url.Values{"query": {query}, "per_page": {strconv.Itoa(limit)}}
}

// Return credited source pages only. Searching never downloads a photo or
// represents it as licensed for the caller's project.
func photoPage(raw, host string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Host != host && u.Host != "www."+host) || len(u.Path) < 2 {
		return ""
	}
	u.RawQuery = ""
	u.Fragment = ""
	if host == "unsplash.com" {
		u.RawQuery = "utm_source=vrooli&utm_medium=referral"
	}
	return u.String()
}

func (p pexels) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
	limit = max(1, min(limit, 20))
	var out struct {
		Photos *[]struct{ URL, Photographer, Alt string }
	}
	if err := p.get(ctx, photoQuery(query, limit), &out); err != nil {
		return SearchPage{}, err
	}
	if out.Photos == nil {
		return SearchPage{}, fmt.Errorf("%s: missing photos", p.name)
	}
	page := SearchPage{Results: make([]RawResult, 0, limit)}
	for _, r := range *out.Photos {
		link := photoPage(r.URL, "pexels.com")
		if link == "" || strings.TrimSpace(r.Photographer) == "" {
			continue
		}
		title := strings.TrimSpace(r.Alt)
		if title == "" {
			title = "Photo by " + r.Photographer
		}
		page.Results = append(page.Results, RawResult{Engine: p.name, URL: link, Title: title, Content: "Photo by " + r.Photographer + " on Pexels", Category: "images"})
		if len(page.Results) == limit {
			break
		}
	}
	return page, nil
}

type unsplashLinks struct{ HTML string }

func (p unsplash) Search(ctx context.Context, query string, limit int) (SearchPage, error) {
	limit = max(1, min(limit, 20))
	var out struct {
		Results *[]struct {
			Description string
			Alt         string `json:"alt_description"`
			Links       unsplashLinks
			User        struct {
				Name  string
				Links unsplashLinks
			}
		}
	}
	if err := p.get(ctx, photoQuery(query, limit), &out); err != nil {
		return SearchPage{}, err
	}
	if out.Results == nil {
		return SearchPage{}, fmt.Errorf("%s: missing photos", p.name)
	}
	page := SearchPage{Results: make([]RawResult, 0, limit)}
	for _, r := range *out.Results {
		link := photoPage(r.Links.HTML, "unsplash.com")
		author := photoPage(r.User.Links.HTML, "unsplash.com")
		if link == "" || author == "" || strings.TrimSpace(r.User.Name) == "" {
			continue
		}
		title := strings.TrimSpace(r.Alt)
		if title == "" {
			title = strings.TrimSpace(r.Description)
		}
		if title == "" {
			title = "Photo by " + r.User.Name
		}
		page.Results = append(page.Results, RawResult{Engine: p.name, URL: link, Title: title, Content: "Photo by " + r.User.Name + " on Unsplash · " + author, Category: "images"})
		if len(page.Results) == limit {
			break
		}
	}
	return page, nil
}
