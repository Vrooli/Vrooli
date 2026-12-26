package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/testutil"
)

func TestBoundSearch(t *testing.T) {
	// [REQ:INTEGRATION-HUB-P1-001]
	h, credentials := testHub(t)
	keys := &fixtureKeys{credentials, "v1"}
	h.credentials = keys
	owner := humanContext("owner")
	req := authed(&commonv1.ConnectionMutationRequest{ConnectionId: "research", ConnectorId: "firecrawl", CredentialValue: "fixture-one"})
	if _, err := h.CreateConnection(owner, req); err != nil {
		t.Fatal(err)
	}
	calls := 0
	key := "fixture-one"
	mode := "ok"
	v := providerVerifier{hub: h, reader: keys, transport: testutil.RoundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.String() != "https://api.firecrawl.dev/v2/search" || r.Header.Get("Authorization") != "Bearer "+key || r.Header.Get("Cf-Access-Jwt-Assertion") != "" || !strings.Contains(string(raw), `"query":"research topic"`) {
			t.Error("wrong target or request")
		}
		result := &http.Response{StatusCode: 200, Header: make(http.Header)}
		text := "result"
		switch mode {
		case "redirect":
			result.StatusCode = 307
			result.Header.Set("Location", "https://example.org")
		case "reflect":
			text = key
		case "error":
			result.StatusCode = 429
			text = key
		}
		result.Body = io.NopCloser(strings.NewReader(`{"success":true,"data":{"web":[{"url":"https://example.org","description":"` + text + `"}]}}`))
		return result, nil
	})}
	const payload = `{"connector":"firecrawl","id":"research","query":"research topic","limit":2}`
	send := func(ctx context.Context, body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/v1/integrations/bound-search", strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("Cf-Access-Jwt-Assertion", "signed")
		r.Header.Set("Content-Type", "application/json")
		v.boundSearch(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "fixture-") || (want == 200 && !strings.Contains(w.Body.String(), "https://example.org")) {
			t.Fatalf("expected %d, got %d", want, w.Code)
		}
	}
	send(context.Background(), payload, 401)
	send(humanContext("other"), payload, 404)
	send(owner, payload, 403)
	send(owner, strings.Replace(payload, "firecrawl", "exa", 1), 404)
	send(owner, strings.Replace(payload, "2}", "21}", 1), 400)
	send(owner, strings.Replace(payload, "2}", `2,"url":"https://example.org"}`, 1), 400)
	bind := authed(&commonv1.ConnectionMutationRequest{ConnectionId: "research", ConnectorId: "firecrawl", BindingScenarioSlug: "web-search", RequiredScopes: []string{"search"}})
	if _, err := h.BindConnection(owner, bind); err != nil {
		t.Fatal(err)
	}
	send(owner, payload, 403)
	bind.Msg.BindingContext = "live-search"
	if _, err := h.BindConnection(owner, bind); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("unapproved provider call")
	}
	send(owner, strings.Replace(payload, "firecrawl", "serpapi", 1), 400)
	send(owner, payload, 200)
	req.Msg.CredentialValue = "fixture-two"
	if _, err := h.RotateConnection(owner, req); err != nil {
		t.Fatal(err)
	}
	keys.version = "v2"
	key = "fixture-two"
	send(owner, payload, 200)
	for _, mode = range []string{"redirect", "reflect", "error"} {
		send(owner, payload, 502)
	}
	if _, err := h.UnbindConnection(owner, bind); err != nil {
		t.Fatal(err)
	}
	send(owner, payload, 403)
	if calls != 5 {
		t.Fatalf("got %d upstream calls", calls)
	}
}

func TestBoundSearchRequiresProviderScope(t *testing.T) {
	for id, scope := range map[string]string{"pexels": "media", "unsplash": "media", "semantic-scholar": "papers", "perplexity": "search"} {
		r := ConnectionRecord{ConnectorID: id, Scopes: []*commonv1.ConnectionScope{{Name: scope, Granted: true}}, Bindings: []*commonv1.ConnectionBinding{{ScenarioSlug: "web-search", Context: "live-search"}}}
		if !searchBound(r) {
			t.Errorf("%s: missing binding", id)
		}
		r.Scopes[0].Granted = false
		if searchBound(r) {
			t.Errorf("%s: denied scope accepted", id)
		}
		r.Scopes[0].Granted = true
		r.Scopes[0].Name = "unrelated"
		if searchBound(r) {
			t.Errorf("%s: wrong scope accepted", id)
		}
	}
}

func TestBoundSearchRejectsCatalogConnectorsWithoutSearchAdapters(t *testing.T) {
	for id, scope := range map[string]string{"openalex": "papers", "serpapi": "search", "notion": "knowledge"} {
		r := ConnectionRecord{
			ConnectorID: id,
			Scopes:      []*commonv1.ConnectionScope{{Name: scope, Granted: true}},
			Bindings:    []*commonv1.ConnectionBinding{{ScenarioSlug: "web-search", Context: "live-search"}},
		}
		if searchBound(r) {
			t.Errorf("%s has no hosted search adapter but was treated as searchable", id)
		}
	}
}

func TestDiscoverySearchLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name, scope, host, body, credit string
	}{
		{"perplexity", "search", "api.perplexity.ai", `{"results":[{"url":"https://example.org","snippet":"Overview"}]}`, "Overview"},
		{"jina", "search", "s.jina.ai", `{"data":[{"url":"https://example.org","title":"Jina result","content":"Overview"}]}`, "Overview"},
		{"semantic-scholar", "papers", "api.semanticscholar.org", `{"data":[{"url":"https://www.semanticscholar.org/paper/example","abstract":"Evidence"}]}`, "Evidence"},
		{"pexels", "media", "api.pexels.com", `{"photos":[{"url":"https://www.pexels.com/photo/1","photographer":"Toni"}]}`, "Photo by Toni on Pexels"},
		{"unsplash", "media", "api.unsplash.com", `{"results":[{"links":{"html":"https://unsplash.com/photos/test"},"user":{"name":"Ari","links":{"html":"https://unsplash.com/@ari"}}}]}`, "Photo by Ari on Unsplash"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub, creds := testHub(t)
			keys := &fixtureKeys{creds, "test-version"}
			hub.credentials = keys
			owner := humanContext("researcher")
			if _, err := hub.CreateConnection(owner, authed(&commonv1.ConnectionMutationRequest{ConnectionId: "source", ConnectorId: tc.name, CredentialValue: "fixture-key"})); err != nil {
				t.Fatal(err)
			}
			binding := authed(&commonv1.ConnectionMutationRequest{ConnectionId: "source", ConnectorId: tc.name, BindingScenarioSlug: "web-search", BindingContext: "live-search", RequiredScopes: []string{tc.scope}})
			if _, err := hub.BindConnection(owner, binding); err != nil {
				t.Fatal(err)
			}
			calls := 0
			v := providerVerifier{hub: hub, reader: keys, transport: testutil.RoundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Host != tc.host || r.Header.Get("Cf-Access-Jwt-Assertion") != "" || strings.Contains(r.URL.String(), "fixture-key") {
					t.Fatal("incorrect provider request")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			search := func(want int) {
				t.Helper()
				r := httptest.NewRequestWithContext(owner, "POST", "/api/v1/integrations/bound-search", strings.NewReader(`{"connector":"`+tc.name+`","id":"source","query":"design","limit":5}`))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Cf-Access-Jwt-Assertion", "signed-fixture")
				w := httptest.NewRecorder()
				v.boundSearch(w, r)
				if w.Code != want || strings.Contains(w.Body.String(), "fixture-key") || (want == 200 && !strings.Contains(w.Body.String(), tc.credit)) {
					t.Fatalf("expected %d with safe response, got %d", want, w.Code)
				}
			}
			search(200)
			if _, err := hub.UnbindConnection(owner, binding); err != nil {
				t.Fatal(err)
			}
			search(403)
			if calls != 1 {
				t.Fatal("unexpected upstream requests")
			}
		})
	}
}
