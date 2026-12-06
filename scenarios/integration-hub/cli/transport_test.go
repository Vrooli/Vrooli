package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHubTransportUsesConfiguredEndpointAndDoesNotFollowRedirect(t *testing.T) {
	var hit bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		http.Redirect(w, r, "https://example.invalid/", http.StatusFound)
	}))
	defer server.Close()
	t.Setenv("INTEGRATION_HUB_API_BASE", server.URL)
	base, client, err := hubTransport(context.Background())
	if err != nil || base != server.URL {
		t.Fatalf("endpoint %q: %v", base, err)
	}
	resp, err := client.Get(base)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if !hit || resp.StatusCode != http.StatusFound {
		t.Fatalf("hit=%v status=%d", hit, resp.StatusCode)
	}
}
