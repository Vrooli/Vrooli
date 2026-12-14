package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

func TestConsoleHubMCPChecks(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/integrations/mcp-checks" || r.Header.Get("Cf-Access-Jwt-Assertion") != "signed-fixture" || r.Header.Get("X-Vrooli-Identity") != "" {
			t.Error("unexpected request")
		}
		switch calls {
		case 3:
			http.Redirect(w, r, "/other", 307)
		case 4:
			w.Write([]byte(`[{"id":"gsc","state":"not_probed"}]`))
		case 5:
			w.WriteHeader(401)
		default:
			w.Write([]byte(`[{"id":"firecrawl","endpoint":"private-value","tools":["private-value"],"state":"protocol_ok","checked_at":"2026-12-13T00:00:00Z"}]`))
		}
	}))
	defer upstream.Close()
	s := &Server{integrationHubURL: upstream.URL}
	for _, tc := range []struct {
		method, body string
		want         int
	}{
		{"GET", "unsigned", 403},
		{"POST", "other-origin", 403},
		{"POST", `{"id":"gsc"}`, 400},
		{"POST", `{"id":"firecrawl","url":"x"}`, 400},
		{"GET", "", 200},
		{"POST", `{"id":"firecrawl"}`, 200},
		{"GET", "", 502},
		{"GET", "", 502},
		{"GET", "", 403},
	} {
		req := consoleHubRequest(tc.method, tc.body)
		if tc.body == "unsigned" {
			req.Header.Del("Cf-Access-Jwt-Assertion")
		}
		if tc.body == "other-origin" {
			req.Header.Set("Origin", "https://other.invalid")
		}
		w := httptest.NewRecorder()
		s.mcpChecksHandler(w, req)
		if w.Code != tc.want || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private-value") || tc.want == 200 && !strings.Contains(w.Body.String(), "firecrawl_search") {
			t.Errorf("%d %s", w.Code, w.Body.String())
		}
	}
	if calls != 5 {
		t.Fatal(calls)
	}
}

func TestMCPProjectionRequiresMatchingEvidence(t *testing.T) {
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	server, ok := catalog.PublicToolServer("firecrawl")
	if !ok {
		t.Fatal("missing server")
	}
	now := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	good := mcpcatalog.PublicHealth{ID: server.ID, Endpoint: server.URL, Tools: server.ExpectedTools, State: "protocol_ok", CheckedAt: now.Format(time.RFC3339)}
	for _, tc := range []struct {
		name, want string
		patch      func(*mcpcatalog.PublicHealth)
	}{
		{"partial", "protocol_ok", func(*mcpcatalog.PublicHealth) {}},
		{"endpoint changed", "unavailable", func(r *mcpcatalog.PublicHealth) { r.Endpoint = "https://example.invalid" }},
		{"tools changed", "unavailable", func(r *mcpcatalog.PublicHealth) { r.Tools = append([]string{"untrusted"}, r.Tools[1:]...) }},
		{"expired", "stale", func(r *mcpcatalog.PublicHealth) { r.CheckedAt = now.Add(-25 * time.Hour).Format(time.RFC3339) }},
		{"clock ahead", "stale", func(r *mcpcatalog.PublicHealth) { r.CheckedAt = now.Add(time.Hour).Format(time.RFC3339) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := good
			tc.patch(&row)
			result, ok := projectMCPChecks(catalog, []mcpcatalog.PublicHealth{row}, now)
			if !ok || len(result) != 7 {
				t.Fatal("incomplete catalog")
			}
			for _, item := range result {
				if item.ID == server.ID {
					if item.State != tc.want || item.Endpoint != server.URL {
						t.Fatal(item)
					}
				} else if item.State != "unavailable" || item.CheckedAt != "" {
					t.Fatal(item)
				}
			}
		})
	}
	if _, ok := projectMCPChecks(catalog, []mcpcatalog.PublicHealth{good, good}, now); ok {
		t.Fatal("accepted duplicate evidence")
	}
}
