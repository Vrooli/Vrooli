package discovery

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type registryRoundTrip func(*http.Request) (*http.Response, error)

func (f registryRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestRegistrySearchProjectsActiveLatestWithProvenance(t *testing.T) {
	client := &http.Client{Transport: registryRoundTrip(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host != "registry.modelcontextprotocol.io" || request.URL.Path != "/v0.1/servers" {
			t.Fatalf("request destination = %s", request.URL)
		}
		query := request.URL.Query()
		if query.Get("search") != "firecrawl" || query.Get("version") != "latest" || query.Get("limit") != "20" || query.Get("cursor") != "opaque/+=" {
			t.Fatalf("request query = %v", query)
		}
		body := `{"servers":[` +
			`{"server":{"name":"org.example/firecrawl","version":"2.0+ok","title":" Firecrawl\u202e hosted ","description":"scrape\nweb","websiteUrl":"https://firecrawl.dev/docs","remotes":[{}]},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","isLatest":true,"publishedAt":"2026-12-01T10:00:00-05:00"}}},` +
			`{"server":{"name":"org.example/firecrawl","version":"1.0","packages":[{}]},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","isLatest":true}}},` +
			`{"server":{"name":"org.example/deprecated","version":"1.0"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"deprecated","isLatest":true}}},` +
			`{"server":{"name":"org.example/old","version":"1.0"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","isLatest":false}}},` +
			`{"server":{"name":"org.example/` + strings.Repeat("a", 256) + `","version":"1.0"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","isLatest":true}}}` +
			`],"metadata":{"nextCursor":"next/+="}}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})}
	request := httptest.NewRequest(http.MethodGet, "/integrations/registry?search=firecrawl&cursor=opaque%2F%2B%3D", nil)
	response := httptest.NewRecorder()
	RegistryHandlerWithClient(client)(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	for _, want := range []string{`"trust":"unreviewed"`, `"source":"Official MCP Registry"`, `"name":"org.example/firecrawl"`, `"version":"2.0+ok"`, `"description":"scrape web"`, `"website":"https://firecrawl.dev/docs"`, `"hosted":true`, `"record_url":"https://registry.modelcontextprotocol.io/v0.1/servers/org.example%2Ffirecrawl/versions/2.0+ok"`, `"next_cursor":"next/+="`, `"published_at":"2026-12-01T15:00:00Z"`} {
		if !strings.Contains(body, want) {
			t.Errorf("response missing %s: %s", want, body)
		}
	}
	if strings.Contains(body, `"version":"1.0"`) || strings.Contains(body, "deprecated") || strings.Contains(body, "old") {
		t.Fatalf("inactive, duplicate, or older rows leaked into projection: %s", body)
	}
}

func TestRegistrySearchBoundsAndDoesNotFollowRedirects(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: registryRoundTrip(func(request *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": []string{"https://attacker.invalid/collect"}}, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
	})}
	for _, input := range []string{"x", strings.Repeat("x", 257), "\u0001valid query", "valid query&cursor=" + url.QueryEscape(strings.Repeat("x", 513))} {
		request := httptest.NewRequest(http.MethodGet, "/?search="+url.QueryEscape(input), nil)
		response := httptest.NewRecorder()
		RegistryHandlerWithClient(client)(response, request)
		if response.Code != http.StatusBadRequest || response.Header().Get("Content-Type") != "application/json" || !strings.Contains(response.Body.String(), `"error"`) {
			t.Errorf("query %q got %d %q %s", input, response.Code, response.Header().Get("Content-Type"), response.Body.String())
		}
	}
	if calls != 0 {
		t.Fatalf("invalid input caused %d upstream requests", calls)
	}
	request := httptest.NewRequest(http.MethodGet, "/?search=valid+query&cursor="+url.QueryEscape(strings.Repeat("x", 513)), nil)
	response := httptest.NewRecorder()
	RegistryHandlerWithClient(client)(response, request)
	if response.Code != http.StatusBadRequest || calls != 0 || response.Header().Get("Content-Type") != "application/json" || !strings.Contains(response.Body.String(), `"error"`) {
		t.Fatalf("oversized cursor status = %d, requests = %d", response.Code, calls)
	}
	request = httptest.NewRequest(http.MethodGet, "/?search=valid+query", nil)
	response = httptest.NewRecorder()
	RegistryHandlerWithClient(client)(response, request)
	if response.Code != http.StatusBadGateway || calls != 1 || response.Header().Get("Content-Type") != "application/json" || !strings.Contains(response.Body.String(), `"error"`) {
		t.Fatalf("redirect status = %d, requests = %d", response.Code, calls)
	}
}

func TestRegistrySearchRejectsOversizedOrMalformedPage(t *testing.T) {
	for name, responseBody := range map[string]string{
		"malformed": `{not json`,
		"oversized": fmt.Sprintf(`{"servers":[],"padding":"%s"}`, strings.Repeat("x", registryMaxBytes)),
		"null list": `{"servers":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			client := &http.Client{Transport: registryRoundTrip(func(request *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(responseBody)), Request: request}, nil
			})}
			request := httptest.NewRequest(http.MethodGet, "/?search=valid+query", nil)
			response := httptest.NewRecorder()
			RegistryHandlerWithClient(client)(response, request)
			if response.Code != http.StatusBadGateway || response.Header().Get("Content-Type") != "application/json" || !strings.Contains(response.Body.String(), `"error"`) {
				t.Fatalf("response = %d %q %s, want JSON 502", response.Code, response.Header().Get("Content-Type"), response.Body.String())
			}
		})
	}
}
