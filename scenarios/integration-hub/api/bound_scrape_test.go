package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/testutil"
)

func TestBoundScrapeRequiresOwnerAndPageFetchBinding(t *testing.T) {
	h, credentials := testHub(t)
	keys := &fixtureKeys{credentials, "v1"}
	h.credentials = keys
	owner := humanContext("owner")
	create := authed(&commonv1.ConnectionMutationRequest{ConnectionId: "research", ConnectorId: "firecrawl", CredentialValue: "fixture-key"})
	if _, err := h.CreateConnection(owner, create); err != nil {
		t.Fatal(err)
	}
	calls := 0
	v := providerVerifier{hub: h, reader: keys, transport: testutil.RoundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return scrapeResponse(`{"success":true,"data":{"markdown":"# Result","metadata":{"title":"Example","sourceURL":"https://example.org/"}}}`), nil
	})}
	send := func(ctx context.Context, payload string, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/bound-scrape", strings.NewReader(payload)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cf-Access-Jwt-Assertion", "signed")
		w := httptest.NewRecorder()
		v.boundScrape(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("expected %d, got %d: %s", want, w.Code, w.Body.String())
		}
	}
	const payload = `{"id":"research","url":"https://example.org"}`
	send(context.Background(), payload, http.StatusUnauthorized)
	send(humanContext("other"), payload, http.StatusNotFound)
	if _, err := h.BindConnection(owner, authed(&commonv1.ConnectionMutationRequest{
		ConnectionId: "research", ConnectorId: "firecrawl", BindingScenarioSlug: "web-search",
		BindingContext: "live-search", RequiredScopes: []string{"search"},
	})); err != nil {
		t.Fatal(err)
	}
	send(owner, payload, http.StatusForbidden)
	if calls != 0 {
		t.Fatal("provider called without page-fetch binding")
	}
}

func TestBoundScrapeMakesOneFixedBoundedProviderRequest(t *testing.T) {
	h, credentials := testHub(t)
	keys := &fixtureKeys{credentials, "v1"}
	h.credentials = keys
	owner := humanContext("owner")
	create := authed(&commonv1.ConnectionMutationRequest{ConnectionId: "research", ConnectorId: "firecrawl", CredentialValue: "fixture-key"})
	if _, err := h.CreateConnection(owner, create); err != nil {
		t.Fatal(err)
	}
	if _, err := h.BindConnection(owner, authed(&commonv1.ConnectionMutationRequest{
		ConnectionId: "research", ConnectorId: "firecrawl", BindingScenarioSlug: "web-search",
		BindingContext: "page-fetch", RequiredScopes: []string{"search"},
	})); err != nil {
		t.Fatal(err)
	}
	calls := 0
	var v providerVerifier
	v = providerVerifier{hub: h, reader: keys, transport: testutil.RoundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		duplicate := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/bound-scrape", strings.NewReader(`{"id":"research","url":"https://example.org/path"}`)).WithContext(owner)
		duplicate.Header.Set("Content-Type", "application/json")
		blocked := httptest.NewRecorder()
		v.boundScrape(blocked, duplicate)
		if blocked.Code != http.StatusTooManyRequests || blocked.Header().Get("Retry-After") == "" {
			t.Fatal("overlapping scrape was not rate limited")
		}
		if r.Method != http.MethodPost || r.URL.String() != firecrawlScrapeURL || r.Header.Get("Authorization") != "Bearer fixture-key" || r.Header.Get("Cf-Access-Jwt-Assertion") != "" {
			t.Fatal("unexpected Firecrawl request destination or headers")
		}
		var body struct {
			URL             string   `json:"url"`
			Formats         []string `json:"formats"`
			OnlyMainContent bool     `json:"onlyMainContent"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.URL != "https://example.org/path" || len(body.Formats) != 1 || body.Formats[0] != "markdown" || !body.OnlyMainContent {
			t.Fatal("unexpected Firecrawl scrape options")
		}
		return scrapeResponse(`{"success":true,"data":{"markdown":"# Result","metadata":{"title":"Example","sourceURL":"https://example.org/path"},"html":"must not escape"}}`), nil
	})}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/bound-scrape", strings.NewReader(`{"id":"research","url":"https://example.org/path"}`)).WithContext(owner)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	v.boundScrape(w, r)
	if w.Code != http.StatusOK || calls != 1 || strings.Contains(w.Body.String(), "must not escape") || strings.Contains(w.Body.String(), "fixture-key") {
		t.Fatalf("unexpected scrape result: status=%d calls=%d body=%s", w.Code, calls, w.Body.String())
	}
	var result boundScrapeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Title != "Example" || result.Markdown != "# Result" || result.URL != "https://example.org/path" {
		t.Fatalf("unexpected normalized response: %+v err=%v", result, err)
	}
}

func TestBoundScrapeRejectsInvalidInputAndProviderOutput(t *testing.T) {
	for i, raw := range []string{
		`{"id":"research","url":"http://example.org"}`,
		`{"id":"research","url":"https://user:pass@example.org"}`,
		`{"id":"research","url":"https://example.org/#fragment"}`,
		`{"id":"research","url":"https://127.0.0.1/admin"}`,
		`{"id":"research","url":"https://service.local/"}`,
		`{"id":"research","url":"https://example.org","extra":true}`,
		`{"id":"research","url":"https://example.org"} {}`,
	} {
		t.Run(fmt.Sprintf("input/%d", i), func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(raw))
			r.Header.Set("Content-Type", "application/json")
			if _, ok := decodeBoundScrapeRequest(w, r); ok {
				t.Fatalf("accepted invalid input %s", raw)
			}
		})
	}
	for _, raw := range []string{
		`{"success":false,"error":"private provider details"}`,
		`{"success":true,"data":{"markdown":""}}`,
		`{"success":true,"data":{"markdown":"fixture-key"}}`,
		`{"success":true,"data":{"markdown":"ok","metadata":{"sourceURL":"http://example.org"}}}`,
	} {
		if _, ok := decodeFirecrawlScrape([]byte(raw), "https://example.org", "fixture-key"); ok {
			t.Fatalf("accepted invalid provider response %s", raw)
		}
	}
	oversized, err := json.Marshal(boundScrapeResponse{URL: "https://example.org", Markdown: strings.Repeat("x", maxScrapeOutput+1)})
	if err != nil || len(oversized) == 0 {
		t.Fatal("could not build bounded-output fixture")
	}
	if _, ok := decodeFirecrawlScrape(oversized, "https://example.org", "fixture-key"); ok {
		t.Fatal("accepted oversized provider output")
	}
}

func scrapeResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
