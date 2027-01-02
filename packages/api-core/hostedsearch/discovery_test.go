package hostedsearch

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/api-core/apihttptest"
)

func TestDiscoveryAdapters(t *testing.T) {
	for _, tc := range []struct{ name, env, endpoint, header, auth, body, empty, content string }{
		{"perplexity", "PERPLEXITY_API_KEY", "https://api.perplexity.ai/search", "Authorization", "Bearer fixture-key", `{"results":[{"title":"Hit","url":"https://example.org","snippet":"summary"},{"title":"other"}]}`, `{"results":[]}`, "summary"},
		{"semantic-scholar", "SEMANTIC_SCHOLAR_API_KEY", "https://api.semanticscholar.org/graph/v1/paper/search", "x-api-key", "fixture-key", `{"data":[{"title":"Hit","url":"https://www.semanticscholar.org/paper/test","abstract":"study"}]}`, `{"total":0}`, "study"},
		{"pexels", "PEXELS_API_KEY", "https://api.pexels.com/v1/search", "Authorization", "fixture-key", `{"photos":[{"url":"https://evil.example/","photographer":"Spoof"},{"url":"https://www.pexels.com/photo/1","alt":"Hit","photographer":"Asha"}]}`, `{"photos":[]}`, "Photo by Asha on Pexels"},
		{"unsplash", "UNSPLASH_ACCESS_KEY", "https://api.unsplash.com/search/photos", "Authorization", "Client-ID fixture-key", `{"results":[{"alt_description":"Hit","links":{"html":"https://unsplash.com/photos/a"},"user":{"name":"Rob","links":{"html":"https://unsplash.com/@rob"}}}]}`, `{"results":[]}`, "Rob on Unsplash · https://unsplash.com/@rob?utm_source=vrooli"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &apihttptest.FakeDoer{}
			d.AddResponse(200, []byte(tc.body))
			d.AddResponse(200, []byte(tc.empty))
			d.AddResponse(200, []byte("{}"))
			d.AddResponse(429, []byte("fixture-key"))
			d.AddError(errors.New("transport error"))
			env, ok := KeyEnv(tc.name)
			if !ok || env != tc.env {
				t.Fatal(env)
			}
			p, err := Keyed(tc.name, "fixture-key", d)
			if err != nil {
				t.Fatal(err)
			}
			q := "design & science + 絵"
			page, err := p.Search(t.Context(), q, 1)
			if err != nil || len(page.Results) != 1 {
				t.Fatal(err, page)
			}
			hit := page.Results[0]
			if hit.Title != "Hit" || !strings.Contains(hit.Content, tc.content) || hit.Engine != tc.name || hit.URL == "" {
				t.Fatal(hit)
			}
			r := d.Requests[0]
			if strings.Split(r.URL.String(), "?")[0] != tc.endpoint || r.Header.Get(tc.header) != tc.auth || strings.Contains(r.URL.String(), "fixture-key") {
				t.Fatal("incorrect credential or endpoint")
			}
			if tc.name == "perplexity" {
				var body map[string]any
				if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body["query"] != q || body["max_results"] != float64(1) {
					t.Fatal("invalid search body")
				}
			} else {
				field := "per_page"
				if tc.name == "semantic-scholar" {
					field = "limit"
				}
				if r.Method != http.MethodGet || r.URL.Query().Get("query") != q || r.URL.Query().Get(field) != "1" {
					t.Fatal("invalid query")
				}
			}
			empty, err := p.Search(t.Context(), q, 1)
			if err != nil || empty.Results == nil || len(empty.Results) != 0 {
				t.Fatal("missing empty list", err)
			}
			for range 3 {
				if _, err = p.Search(t.Context(), q, 1); err == nil || strings.Contains(err.Error(), "fixture-key") {
					t.Fatal("invalid or failed response accepted or leaked")
				}
			}
		})
	}
}

func TestJinaSearchUsesManagedCredentialAndBoundedRequest(t *testing.T) {
	d := &apihttptest.FakeDoer{}
	d.AddResponse(200, []byte(`{"data":[{"title":"Hit","url":"https://example.org","content":"summary"}]}`))
	env, ok := KeyEnv("jina")
	if !ok || env != "JINA_API_KEY" {
		t.Fatal("Jina key environment missing", env)
	}
	p, err := Keyed("jina", "fixture-key", d)
	if err != nil {
		t.Fatal(err)
	}
	page, err := p.Search(t.Context(), "design & science", 100)
	if err != nil || len(page.Results) != 1 || page.Results[0].Content != "summary" || page.Results[0].Engine != "jina" {
		t.Fatal(page, err)
	}
	r := d.Requests[0]
	if r.Method != http.MethodPost || r.URL.String() != "https://s.jina.ai/search" || r.Header.Get("Authorization") != "Bearer fixture-key" || r.Header.Get("Accept") != "application/json" {
		t.Fatal("unexpected Jina request", r.Method, r.URL, r.Header)
	}
	var body map[string]any
	if json.NewDecoder(r.Body).Decode(&body) != nil || body["q"] != "design & science" || body["num"] != float64(20) {
		t.Fatal("unexpected Jina request body", body)
	}
}
