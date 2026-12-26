package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/integration-hub/cli/internal/testutil"
)

func TestHubTransportUsesConfiguredEndpointAndDoesNotFollowRedirect(t *testing.T) {
	var hit bool
	server := testutil.Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		http.Redirect(w, r, "https://example.invalid/", http.StatusFound)
	}))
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

func TestHubTransportRejectsUnsafeOverrides(t *testing.T) {
	for _, base := range []string{"http://external.test", "https://private@external.test", "https://external.test?token=private", "https://external.test#private", ":private"} {
		t.Setenv("INTEGRATION_HUB_API_BASE", base)
		if _, _, err := hubTransport(t.Context()); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("unsafe override accepted or echoed")
		}
	}
}
