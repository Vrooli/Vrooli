package main

import (
	"encoding/json"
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
		case 1:
			w.Write([]byte(`{"schema_version":1,"total":1,"rows":[{"id":"firecrawl","endpoint":"private-value","tools":["private-value"],"state":"not_probed"}]}`))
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
		if tc.want == 200 && tc.method == "GET" {
			var got mcpcatalog.PublicHealthSnapshot
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.SchemaVersion != 1 || got.Total != publicServerCount(t) || got.Total != len(got.Rows) {
				t.Fatal("GET must supply complete health snapshot to browser")
			}
		}
		if tc.want == 200 && tc.method == "POST" {
			var got []mcpcatalog.PublicHealth
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got) != publicServerCount(t) {
				t.Fatal("POST must supply health rows to browser")
			}
		}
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
			if !ok || len(result) != publicServerCount(t) {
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

func TestMCPWireCompatibility(t *testing.T) {
	for _, c := range []struct {
		body, id string
		ok       bool
	}{
		{`[{"id":"firecrawl"}]`, "", true},
		{`[{"id":"firecrawl"}]`, "grep-app", false},
		{`{"schema_version":1,"total":2,"rows":[{"id":"firecrawl"}]}`, "", false},
		{`{"schema_version":2,"total":1,"rows":[{"id":"firecrawl"}]}`, "", false},
		{`{"schema_version":1,"total":0,"rows":[]}`, "", false},
	} {
		if _, ok := decodeMCPHealth([]byte(c.body), c.id); ok != c.ok {
			t.Errorf("unexpected acceptance for %s", c.body)
		}
	}
}

func publicServerCount(t *testing.T) int {
	t.Helper()
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, server := range catalog.Servers {
		if server.AllowPublicCalls {
			n++
		}
	}
	if n == 0 {
		t.Fatal("no public MCP servers")
	}
	return n
}
