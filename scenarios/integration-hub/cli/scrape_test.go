package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestScrapeCommandUsesOwnerBoundHubRoute(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/integrations/bound-scrape" || r.Header.Get("Cf-Access-Jwt-Assertion") != "signed" {
			t.Fatal("unexpected Hub request")
		}
		var body map[string]string
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["id"] != "research" || body["url"] != "https://example.org/page" {
			t.Fatal("unexpected scrape request")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"url":"https://example.org/page","title":"Example","markdown":"# Page"}`))
	}))
	defer server.Close()
	client := &http.Client{Timeout: 2 * time.Second}
	result, err := scrapeCommand(context.Background(), client, server.URL, "signed", []string{"--id", "research", "--url", "https://example.org/page"})
	if err != nil || result == nil {
		t.Fatalf("scrape command failed: result=%v err=%v", result, err)
	}
}

func TestScrapeCommandRejectsUnsafeTargets(t *testing.T) {
	for _, target := range []string{"http://example.org", "https://user:pass@example.org", "https://example.org/#fragment", "https://127.0.0.1/admin", "https://service.local/", "https://example.org\nX-Evil: true"} {
		if _, err := scrapeCommand(context.Background(), nil, "https://hub.example", "", []string{"--id", "research", "--url", target}); err == nil {
			t.Errorf("accepted unsafe target %q", target)
		}
	}
	if _, err := scrapeCommand(context.Background(), nil, "https://hub.example", "", []string{"--id", "research", "--url", "https://example.org", "unexpected"}); err == nil || !strings.Contains(err.Error(), "requires --id") {
		t.Fatalf("unexpected positional argument result: %v", err)
	}
}

func TestScrapeHelpIsAvailableWithoutHubConnection(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"scrape", "--help"}, "", strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "integration-hub scrape --id CONNECTION_ID") || !strings.Contains(out.String(), "page-fetch") {
		t.Fatalf("incomplete scrape help: %s", out.String())
	}
}
