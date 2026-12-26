package discovery

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type repositorySearchRoundTrip func(*http.Request) (*http.Response, error)

func (f repositorySearchRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestGitHubRepositorySearchReturnsBoundedAttributedUnreviewedMetadata(t *testing.T) { // [REQ:API-LIB-P0-002]
	items := make([]map[string]any, repositorySearchLimit)
	for i := range items {
		items[i] = map[string]any{
			"full_name":   fmt.Sprintf("owner/repo-%d", i),
			"html_url":    fmt.Sprintf("https://github.com/owner/repo-%d", i),
			"description": "Web APIs and MCP sources\u202e",
			"topics":      []string{"api", "mcp"}, "stargazers_count": 42, "forks_count": 3,
			"updated_at": "2026-12-14T08:00:00-05:00",
			"license":    map[string]any{"name": "MIT License", "spdx_id": "MIT"},
		}
	}
	body, _ := json.Marshal(map[string]any{"total_count": 42, "incomplete_results": true, "items": items})
	client := &http.Client{Transport: repositorySearchRoundTrip(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host != "api.github.com" || request.URL.Path != "/search/repositories" {
			t.Fatalf("request destination = %s", request.URL)
		}
		if request.URL.Query().Get("q") != "awesome free ai apis" || request.URL.Query().Get("page") != "1" || request.URL.Query().Get("per_page") != "20" {
			t.Fatalf("request query = %v", request.URL.Query())
		}
		if request.Header.Get("Accept") != "application/vnd.github+json" || request.Header.Get("X-GitHub-Api-Version") != "2022-11-28" || request.Header.Get("User-Agent") == "" {
			t.Fatalf("missing GitHub API headers: %v", request.Header)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(string(body))), Request: request}, nil
	})}
	window := &repositorySearchWindow{now: func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }}
	request := httptest.NewRequest(http.MethodGet, "/?search="+url.QueryEscape("awesome free ai apis"), nil)
	response := httptest.NewRecorder()
	RepositorySearchHandlerWithClient(client, window)(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	var got repositorySearchResponse
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Results) != 20 || got.TotalCount != 42 || got.NextPage != 2 || !got.Incomplete || got.Trust != "unreviewed" || got.Source != "GitHub repository search" || got.SearchedFor != "awesome free ai apis" {
		t.Fatalf("unexpected search envelope: %+v", got)
	}
	first := got.Results[0]
	if first.FullName != "owner/repo-0" || first.URL != "https://github.com/owner/repo-0" || first.SPDXID != "MIT" || first.Stars != 42 || first.Forks != 3 || first.UpdatedAt != "2026-12-14T13:00:00Z" {
		t.Fatalf("unexpected projected repository: %+v", first)
	}
	if strings.Contains(first.Description, "\u202e") || !strings.Contains(got.RightsNote, "does not establish rights") {
		t.Fatalf("display text or rights caveat missing: %+v, %s", first, got.RightsNote)
	}
}

func TestGitHubRepositorySearchRejectsInvalidQueriesBeforeNetwork(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: repositorySearchRoundTrip(func(request *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"total_count":0,"incomplete_results":false,"items":[]}`)), Request: request}, nil
	})}
	window := &repositorySearchWindow{}
	for _, query := range []string{"", "x", strings.Repeat("x", 257), "bad\u0001query"} {
		request := httptest.NewRequest(http.MethodGet, "/?search="+url.QueryEscape(query), nil)
		response := httptest.NewRecorder()
		RepositorySearchHandlerWithClient(client, window)(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("query %q got status %d, want 400", query, response.Code)
		}
	}
	for _, page := range []string{"0", "11", "1&", "nope"} {
		request := httptest.NewRequest(http.MethodGet, "/?search=AI&page="+url.QueryEscape(page), nil)
		response := httptest.NewRecorder()
		RepositorySearchHandlerWithClient(client, window)(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("page %q got status %d, want 400", page, response.Code)
		}
	}
	if calls != 0 {
		t.Fatalf("invalid input caused %d upstream calls", calls)
	}
}

func TestGitHubRepositorySearchQueryLimitsAreMeasuredInUTF8Bytes(t *testing.T) {
	for _, query := range []string{"é", strings.Repeat("x", 256)} {
		if got, err := repositorySearchQuery([]string{query}); err != nil || got != query {
			t.Errorf("valid %d-byte query was rejected: got %q, err %v", len(query), got, err)
		}
	}
	for _, query := range []string{"x", strings.Repeat("x", 257)} {
		if _, err := repositorySearchQuery([]string{query}); err == nil {
			t.Errorf("invalid %d-byte query was accepted", len(query))
		}
	}
}

func TestGitHubRepositorySearchBoundsRateAndResponseHandling(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	window := &repositorySearchWindow{now: func() time.Time { return now }}
	calls := 0
	client := &http.Client{Transport: repositorySearchRoundTrip(func(request *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"total_count":0,"incomplete_results":false,"items":[]}`)), Request: request}, nil
	})}
	for i := 0; i < 5; i++ {
		request := httptest.NewRequest(http.MethodGet, "/?search=AI", nil)
		response := httptest.NewRecorder()
		RepositorySearchHandlerWithClient(client, window)(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("request %d status = %d", i+1, response.Code)
		}
	}
	request := httptest.NewRequest(http.MethodGet, "/?search=AI", nil)
	response := httptest.NewRecorder()
	RepositorySearchHandlerWithClient(client, window)(response, request)
	if response.Code != http.StatusTooManyRequests || response.Header().Get("Retry-After") != "60" || calls != 5 {
		t.Fatalf("local rate bound status=%d retry=%q upstream_calls=%d", response.Code, response.Header().Get("Retry-After"), calls)
	}

	for _, tc := range []struct {
		name   string
		status int
		header http.Header
		body   string
		want   int
	}{
		{"redirect", http.StatusFound, http.Header{"Location": []string{"https://attacker.invalid"}}, "", http.StatusBadGateway},
		{"wrong content type", http.StatusOK, http.Header{"Content-Type": []string{"text/html"}}, "{}", http.StatusBadGateway},
		{"malformed content type parameters", http.StatusOK, http.Header{"Content-Type": []string{"application/json; broken"}}, "{}", http.StatusBadGateway},
		{"lookalike content type", http.StatusOK, http.Header{"Content-Type": []string{"application/jsonp"}}, "{}", http.StatusBadGateway},
		{"oversized", http.StatusOK, http.Header{"Content-Type": []string{"application/json"}}, strings.Repeat("x", repositorySearchMaxBytes+1), http.StatusBadGateway},
		{"rate limited", http.StatusForbidden, http.Header{"X-Ratelimit-Remaining": []string{"0"}, "Retry-After": []string{"31"}}, "{}", http.StatusTooManyRequests},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := &http.Client{Transport: repositorySearchRoundTrip(func(request *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Header: tc.header, Body: io.NopCloser(strings.NewReader(tc.body)), Request: request}, nil
			})}
			request := httptest.NewRequest(http.MethodGet, "/?search=AI", nil)
			response := httptest.NewRecorder()
			RepositorySearchHandlerWithClient(transport, &repositorySearchWindow{})(response, request)
			if response.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", response.Code, tc.want, response.Body.String())
			}
			if tc.want == http.StatusTooManyRequests && response.Header().Get("Retry-After") != "31" {
				t.Fatalf("Retry-After = %q", response.Header().Get("Retry-After"))
			}
		})
	}
}

func TestGitHubRepositorySearchSkipsUnsafeRepositoryMetadata(t *testing.T) {
	page := githubSearchPage{TotalCount: 2, Items: []githubRepository{
		{FullName: "valid/repo", HTMLURL: "https://github.com/valid/repo", License: &struct {
			Name   string `json:"name"`
			SPDXID string `json:"spdx_id"`
		}{Name: "Other", SPDXID: "NOASSERTION"}},
		{FullName: "evil/repo", HTMLURL: "https://attacker.invalid/evil/repo"},
	}}
	got := projectGitHubRepositories(page, "query", 10)
	if len(got.Results) != 1 || got.Results[0].FullName != "valid/repo" || got.Results[0].SPDXID != "" || got.NextPage != 0 {
		t.Fatalf("unsafe or non-latest repository metadata projected: %+v", got)
	}
}

func TestDecodeGitHubSearchPageRequiresCompleteEnvelope(t *testing.T) {
	for _, raw := range []string{
		`{}`,
		`{"total_count":0,"items":[]}`,
		`{"incomplete_results":false,"items":[]}`,
		`{"total_count":0,"incomplete_results":false}`,
		`{"total_count":0,"incomplete_results":false,"items":null}`,
	} {
		if _, err := decodeGitHubSearchPage(strings.NewReader(raw)); err == nil {
			t.Errorf("accepted incomplete GitHub search envelope %s", raw)
		}
	}
	page, err := decodeGitHubSearchPage(strings.NewReader(`{"total_count":0,"incomplete_results":false,"items":[]}`))
	if err != nil || page.TotalCount != 0 || page.IncompleteResults || len(page.Items) != 0 {
		t.Fatalf("valid empty search rejected: %+v, %v", page, err)
	}
}
